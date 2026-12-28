package service

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type flood struct{ open, opened, refused, other atomic.Int64 }

func (l *flood) run(port, count int, pause time.Duration, done chan struct{}) {
	for range count {
		go func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
				if err != nil {
					l.refused.Add(1)
					if pause > 0 {
						time.Sleep(pause)
					}
					continue
				}
				l.opened.Add(1)
				l.open.Add(1)
				conn.SetReadDeadline(time.Now().Add(5 * time.Second))
				io.Copy(io.Discard, conn)
				conn.Close()
				l.open.Add(-1)
			}
		}()
	}
}

func (l *flood) String() string {
	return fmt.Sprintf("open %d, opened %d, refused %d", l.open.Load(), l.opened.Load(), l.refused.Load())
}

// TestMain also serves as the flooding program.
func TestMain(m *testing.M) {
	if port, _ := strconv.Atoi(os.Getenv("FLOOD_PORT")); port != 0 {
		count, _ := strconv.Atoi(os.Getenv("FLOOD_COUNT"))
		pause, _ := time.ParseDuration(os.Getenv("FLOOD_PAUSE"))
		var l flood
		l.run(port, count, pause, make(chan struct{}))
		for i := range 20 {
			time.Sleep(500 * time.Millisecond)
			if i%4 == 1 {
				fmt.Println("  flood:", l.String())
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestProbe(t *testing.T) {
	for _, outside := range []bool{false, true} {
		for _, count := range []int{200, 500, 960} {
			for _, pause := range []time.Duration{0, 10 * time.Millisecond, 100 * time.Millisecond} {
				t.Run(fmt.Sprintf("outside=%t/count=%d/pause=%v", outside, count, pause), func(t *testing.T) {
					f := start(t)
					var l flood
					if outside {
						flooder := exec.Command(os.Args[0])
						flooder.Env = append(os.Environ(), fmt.Sprintf("FLOOD_PORT=%d", f.port), fmt.Sprintf("FLOOD_COUNT=%d", count), fmt.Sprintf("FLOOD_PAUSE=%v", pause))
						flooder.Stdout = os.Stdout
						if err := flooder.Start(); err != nil { t.Fatal(err) }
						defer func() { flooder.Process.Kill(); flooder.Wait() }()
					} else {
						done := make(chan struct{})
						defer close(done)
						l.run(f.port, count, pause, done)
					}
					began := time.Now()
					var mu sync.Mutex
					for _, at := range []time.Duration{250, 500, 1000, 2000, 4000, 7000} {
						time.Sleep(time.Until(began.Add(at * time.Millisecond)))
						asked := time.Now()
						request, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/mcp", f.port), nil)
						request.Header.Set("Authorization", "Bearer "+token)
						request.Close = true
						client := &http.Client{Transport: &http.Transport{}, Timeout: 10 * time.Second}
						response, err := client.Do(request)
						result := ""
						if err != nil {
							result = err.Error()
						} else {
							response.Body.Close()
							result = response.Status
						}
						mu.Lock()
						fmt.Printf("  at %4d ms: %v after %v (%v)\n", at, result, time.Since(asked).Round(time.Millisecond), &l)
						mu.Unlock()
					}
				})
			}
		}
	}
}
