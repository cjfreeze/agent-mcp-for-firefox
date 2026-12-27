package service

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const (
	maxBody     = 4 << 20
	maxCalls    = 16
	callTime    = 130 * time.Second // Firefox ends calls sooner, with a better message.
	respondTime = 30 * time.Second
)

func (s *Service) newHTTPServer() *http.Server {
	return &http.Server{
		Handler:           http.HandlerFunc(s.handle),
		ConnContext:       withConn,
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
}

type connKey struct{}

func withConn(ctx context.Context, conn net.Conn) context.Context {
	return context.WithValue(ctx, connKey{}, conn)
}

func (s *Service) handle(w http.ResponseWriter, r *http.Request) {
	settings := s.settings.Load()
	local := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr).AddrPort()

	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !validHost(r.Host, local) {
		refuse(w, "The Host header must be this server's own address.", http.StatusForbidden)
		return
	}
	for _, origin := range r.Header.Values("Origin") {
		if !slices.Contains(settings.AllowedOrigins, origin) {
			refuse(w, "This Origin is not allowed.", http.StatusForbidden)
			return
		}
	}
	if settings.unreadable {
		refuse(w, unreadable(), http.StatusServiceUnavailable)
		return
	}
	if settings.TokenRequired && !validToken(r.Header.Get("Authorization"), settings.Token) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		refuse(w, "Missing or wrong token.", http.StatusUnauthorized)
		return
	}
	if !r.Context().Value(connKey{}).(*httpConn).admit() {
		refuse(w, "Too many connections are open.", http.StatusServiceUnavailable)
		return
	}
	if r.URL.Path != "/mcp" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Only POST is supported.", http.StatusMethodNotAllowed)
		return
	}
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/json" {
		http.Error(w, "The Content-Type must be application/json.", http.StatusUnsupportedMediaType)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
		http.Error(w, "The request is too large.", http.StatusRequestEntityTooLarge)
		return
	} else if err != nil {
		return
	}
	// Otherwise the read limit would end a call that waits for the user.
	http.NewResponseController(w).SetReadDeadline(time.Time{})
	admitted := func() bool { return s.settings.Load() == settings }
	s.answer(w, r, body, admitted)
}

// refuse also closes the connection, so that strangers can't hold them all.
func refuse(w http.ResponseWriter, message string, status int) {
	w.Header().Set("Connection", "close")
	http.Error(w, message, status)
}

// A page can't get past this by pointing its own domain name at us, because
// only addresses and "localhost" are accepted.
func validHost(host string, local netip.AddrPort) bool {
	if name, port, err := net.SplitHostPort(host); err == nil && name == "localhost" {
		host = net.JoinHostPort("127.0.0.1", port)
	}
	address, err := netip.ParseAddrPort(host)
	if err != nil || address.Port() != local.Port() {
		return false
	}
	ip := address.Addr().Unmap()
	return ip.IsLoopback() || ip == local.Addr().Unmap()
}

func validToken(header, token string) bool {
	scheme, given, _ := strings.Cut(header, " ")
	return token != "" && strings.EqualFold(scheme, "Bearer") &&
		subtle.ConstantTimeCompare([]byte(given), []byte(token)) == 1
}

func (s *Service) answer(w http.ResponseWriter, r *http.Request, body []byte, admitted func() bool) {
	request, failed := parseRequest(body)
	if failed != nil {
		respond(w, nil, nil, failed)
		return
	}
	current := request.isCurrent(r.Header)
	check := request.checkOlder
	if current {
		check = request.checkCurrent
	}
	if failed := check(r.Header); failed != nil {
		respond(w, request.ID, nil, failed)
		return
	}
	if request.isNotification() {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	ctx := r.Context()
	if !current {
		// In the older versions, a closed connection doesn't mean "cancel".
		ctx = context.WithoutCancel(ctx)
	}
	result, failed := s.run(ctx, request, current, admitted)
	if result != nil && current {
		result = complete(result)
	}
	respond(w, request.ID, result, failed)
}

func (s *Service) run(ctx context.Context, r *request, current bool, admitted func() bool) (object, *rpcError) {
	switch {
	case r.Method == "server/discover":
		return discoverResult(), nil
	case r.Method == "tools/list":
		return toolsResult(), nil
	case r.Method == "tools/call":
		if inputs[r.Params.Name] == nil {
			return nil, &rpcError{Code: codeInvalidParams, Message: "Unknown tool: " + r.Params.Name}
		}
		result := s.callTool(ctx, r, admitted)
		return object{"content": result.Content, "isError": result.IsError}, nil
	case r.Method == "initialize" && !current:
		return initializeResult(r), nil
	case r.Method == "ping" && !current:
		return object{}, nil
	}
	failed := &rpcError{Code: codeUnknownMethod, Message: "Unknown method: " + r.Method}
	if current {
		failed.status = http.StatusNotFound
	}
	return nil, failed
}

func (s *Service) callTool(ctx context.Context, r *request, admitted func() bool) Result {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return failure("Busy: too many calls are running. Try again when one has finished.")
	}
	arguments := r.Params.Arguments
	if arguments == nil {
		arguments = json.RawMessage("{}")
	}
	if err := checkArguments(r.Params.Name, arguments); err != nil {
		return failure("Wrong arguments: " + err.Error() + ". Nothing was done.")
	}
	return s.bridge.call(ctx, Call{Type: "call", Tool: r.Params.Name, Arguments: arguments}, admitted)
}

func respond(w http.ResponseWriter, id json.RawMessage, result object, failed *rpcError) {
	reply := object{"jsonrpc": "2.0"}
	if id != nil {
		reply["id"] = id
	}
	status := http.StatusOK
	if failed != nil {
		reply["error"] = failed
		if failed.status != 0 {
			status = failed.status
		}
	} else {
		reply["result"] = result
	}
	// The time limit starts here, because the call itself may wait for the user.
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(respondTime))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	encoder.Encode(reply)
}
