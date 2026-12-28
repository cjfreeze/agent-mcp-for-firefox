package test

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const (
	password   = "pw-7f3a9c\"é"
	typed      = "typed-51d0e2"
	cardNumber = "4111111111111111"
	secretsOn  = "access = allow\nhuman_tabs = full\nsaved_logins = on\nsaved_cards = on"
)

// keepsSecrets fails if a secret shows up in anything an agent or a log could see.
func (b *browser) keepsSecrets(outputs ...string) {
	b.Helper()
	seen := strings.Join(append(outputs, b.traffic.String(), b.output.String(), b.read(b.dir.Log())), "\n")
	for _, secret := range []string{password, "pw-7f3a9c", typed, strings.ToUpper(typed), cardNumber, "4111 1111", "11111111"} {
		if strings.Contains(seen, secret) {
			b.Errorf("%q was shown", secret)
		}
	}
}

func (b *browser) saveLogin(origin, username string) {
	b.Helper()
	b.js(`
		const login = Cc["@mozilla.org/login-manager/loginInfo;1"].createInstance(Ci.nsILoginInfo);
		login.init(args[0], args[0], null, args[1], args[2], "", "");
		await Services.logins.addLoginAsync(login);
	`, origin, username, password)
}

// keyStore uses a key of its own, not the one that protects the user's cards.
const keyStore = `
	const { OSKeyStore } = ChromeUtils.importESModule("resource://gre/modules/OSKeyStore.sys.mjs");
	OSKeyStore.STORE_LABEL = "Agent MCP test";
`

func (b *browser) saveCard() {
	b.Helper()
	b.Cleanup(func() { b.js(keyStore + `await OSKeyStore.cleanup()`) })
	b.js(keyStore+`
		const { formAutofillStorage } = ChromeUtils.importESModule("resource://autofill/FormAutofillStorage.sys.mjs");
		await formAutofillStorage.initialize();
		// Firefox may be moving its cards to another storage just then, and loses a card that is added meanwhile.
		do {
			await formAutofillStorage.creditCards.add({ "cc-name": "Test Owner", "cc-number": args[0], "cc-exp-month": 4, "cc-exp-year": 2031 });
		} while (!(await formAutofillStorage.creditCards.getAll()).length);
	`, cardNumber)
	b.signIn("not needed")
}

// signIn stands in for the system's own sign-in, which no test can answer.
func (b *browser) signIn(answer string) {
	b.Helper()
	b.js(`
		const { OSKeyStore } = ChromeUtils.importESModule("resource://gre/modules/OSKeyStore.sys.mjs");
		const name = "extensions.formautofill.creditCards.os-auth.locked.enabled";
		OSKeyStore.canReauth = () => args[0] !== "not needed";
		const original = (OSKeyStore.original ??= OSKeyStore.ensureLoggedIn);
		OSKeyStore.asked = 0;
		OSKeyStore.ensureLoggedIn = async (message, ...rest) => {
			if (!message) {
				return original.call(OSKeyStore, message, ...rest);
			}
			OSKeyStore.asked += 1;
			return { authenticated: args[0] === "accepted" };
		};
		Services.prefs.unlockPref(name);
		Services.prefs.getDefaultBranch("").setBoolPref(name, args[0] !== "turned off");
		Services.prefs.lockPref(name);
	`, answer)
}

// ownSignIn goes back to Firefox's own code after signIn, and replaces only the
// system's dialog.
func (b *browser) ownSignIn() {
	b.Helper()
	b.signIn("accepted")
	b.js(`
		const { OSKeyStore } = ChromeUtils.importESModule("resource://gre/modules/OSKeyStore.sys.mjs");
		OSKeyStore.ensureLoggedIn = OSKeyStore.original;
		OSKeyStore.dialogs = [];
		const dialog = {
			QueryInterface: ChromeUtils.generateQI(["nsIOSReauthenticator"]),
			asyncReauthenticateUser: () => new Promise((resolve) => OSKeyStore.dialogs.push(resolve)),
		};
		Components.manager.QueryInterface(Ci.nsIComponentRegistrar).registerFactory(
			Services.uuid.generateUUID(), "", "@mozilla.org/security/osreauthenticator;1",
			{ QueryInterface: ChromeUtils.generateQI(["nsIFactory"]), createInstance: (iid) => dialog.QueryInterface(iid) },
		);
	`)
}

// openDialogs returns how many sign-ins are open.
func (b *browser) openDialogs() string {
	b.Helper()
	return b.js(`return ChromeUtils.importESModule("resource://gre/modules/OSKeyStore.sys.mjs").OSKeyStore.dialogs.length`)
}

// answerDialog waits for a sign-in and answers it.
func (b *browser) answerDialog(accept bool) {
	b.Helper()
	b.eventually("a sign-in", func() bool { return b.openDialogs() == "1" })
	b.js(`ChromeUtils.importESModule("resource://gre/modules/OSKeyStore.sys.mjs").OSKeyStore.dialogs.shift()([args[0]])`, accept)
}

// card returns the id of the only saved card.
func (b *browser) card() string {
	b.Helper()
	var cards []struct{ Card string }
	b.decode(b.succeeds(b.call("list_cards", nil)), &cards)
	if len(cards) != 1 {
		b.Fatalf("%d cards are listed, want 1", len(cards))
	}
	return cards[0].Card
}

// lock sets a Primary Password and locks Firefox with it.
func (b *browser) lock() {
	b.Helper()
	b.js(`
		const token = Cc["@mozilla.org/security/internalkeytoken;1"].createInstance(Ci.nsIPKCS11Token);
		await token.changePassword("", "primary");
		await token.logout();
	`)
}

// fill runs the fill command with a value in the pipe.
func (b *browser) fill(value string, arguments ...string) (string, error) {
	command := exec.Command(program, append([]string{"fill"}, arguments...)...)
	command.Env = append(os.Environ(), homeVariables(b.home)...)
	command.Stdin = strings.NewReader(value)
	output, err := command.CombinedOutput()
	b.traffic.Write(output)
	return string(output), err
}

func (p *page) valueOf(id string) string {
	p.Helper()
	var value string
	p.decode(p.inPage(false, `document.getElementById("`+id+`").value`), &value)
	return value
}

// reveal makes every field show its content, and expects the agent not to see it.
func (p *page) reveal() {
	p.Helper()
	p.inPage(false, `document.querySelectorAll("input").forEach((field) => { field.type = "text"; field.autocomplete = "off"; })`)
	p.look()
	p.succeeds(p.try("read_text", args{}))
	for _, field := range []string{"password", "number", "code"} {
		if p.inPage(false, `document.getElementById("`+field+`")?.value ?? ""`) == `""` {
			continue
		}
		p.succeeds(p.try("read_text", args{"element": p.ref(`textbox "` + strings.ToUpper(field[:1]) + field[1:] + `"`)}))
	}
	p.keepsSecrets()
}

func (p *page) notSubmitted() {
	p.Helper()
	if title := p.inPage(false, "document.title"); title == `"Submitted"` {
		p.Error("the form was submitted")
	}
}

func TestFillLogin(t *testing.T) {
	s := startSites(t)
	b := start(t, secretsOn)
	b.saveLogin("http://localhost:"+s.port, "ann")
	b.saveLogin("http://127.0.0.1:"+s.port, "bob")
	b.saveLogin("http://one.test:"+s.port, "cat")
	p := b.page(s.url("localhost", "/login"))

	list := b.succeeds(p.try("list_logins", args{}))
	if list != `{"site":"http://localhost:`+s.port+`","usernames":["ann"]}` {
		t.Errorf("wrong logins: %s", list)
	}
	b.fails(p.try("fill_login", args{"username": "bob"}), "no login with this user name")
	if answer := b.succeeds(p.try("fill_login", args{"username": "ann"})); answer != `{"username":"filled","password":"filled"}` {
		t.Errorf("filled %s", answer)
	}
	if p.valueOf("name") != "ann" || p.valueOf("password") != password {
		t.Error("the form doesn't hold the login")
	}
	if fields := p.inPage(false, `[...document.querySelectorAll("#signup input")].map((field) => field.value).join("")`); fields != `""` {
		t.Error("the login went into the sign-up form")
	}
	p.notSubmitted()
	p.reveal()
	b.fails(p.try("fill_login", args{"username": "ann", "element": "e999999"}), "not in the latest snapshot")

	plain := b.page(s.url("one.test", "/login"))
	b.fails(plain.try("list_logins", args{}), "only for HTTPS")
	b.fails(plain.try("fill_login", args{"username": "cat"}), "only for HTTPS")
	b.fails(b.page(s.url("localhost", "/plain")).try("fill_login", args{"username": "ann"}), "No login form")
	b.keepsSecrets()
}

func TestFillLoginInFrame(t *testing.T) {
	s := startSites(t)
	b := start(t, secretsOn)
	b.saveLogin("http://127.0.0.1:"+s.port, "bob")
	p := b.page(s.url("localhost", "/frame?src="+s.url("127.0.0.1", "/login")))
	b.fails(p.try("fill_login", args{"username": "bob"}), "no login with this user name")
	b.succeeds(p.try("fill_login", args{"username": "bob", "element": p.ref(`textbox "Name"`)}))
	var value string
	b.decode(p.inPage(true, `document.getElementById("password").value`), &value)
	if value != password {
		t.Error("the frame's form doesn't hold the login")
	}

	field := p.ref(`textbox "Name"`)
	b.configure(secretsOn + "\n[127.0.0.1]\nsaved_logins = off")
	b.fails(p.try("fill_login", args{"username": "bob", "element": field}), "saved_logins")
	b.configure(secretsOn + "\n[localhost]\nsaved_logins = off")
	b.fails(p.try("fill_login", args{"username": "bob", "element": field}), "saved_logins")

	mixed := b.page(s.url("one.test", "/frame?src="+s.url("127.0.0.1", "/login")))
	b.fails(mixed.try("fill_login", args{"username": "bob", "element": mixed.ref(`textbox "Name"`)}), "only for HTTPS")
	b.keepsSecrets()
}

func TestFillCard(t *testing.T) {
	s := startSites(t)
	b := start(t, secretsOn)
	b.saveCard()
	b.humanOpens(s.url("one.test", "/plain"))
	var cards []struct {
		Card, Brand string
		LastFour    string `json:"last_four"`
	}
	b.decode(b.succeeds(b.call("list_cards", nil)), &cards)
	if len(cards) != 1 || cards[0].Brand != "visa" || cards[0].LastFour != "1111" {
		t.Fatalf("wrong cards: %+v", cards)
	}
	card := cards[0].Card

	p := b.page(s.url("localhost", "/pay"))
	var filled map[string]string
	b.decode(b.succeeds(p.try("fill_card", args{"card": card})), &filled)
	for _, name := range []string{"cc-name", "cc-number", "cc-exp-month", "cc-exp-year"} {
		if filled[name] != "filled" {
			t.Errorf("%s: %q", name, filled[name])
		}
	}
	if filled["cc-csc"] != "not filled" {
		t.Errorf("security code: %q", filled["cc-csc"])
	}
	if p.valueOf("number") != cardNumber || p.valueOf("month") != "4" || !strings.HasSuffix(p.valueOf("year"), "31") {
		t.Errorf("the form holds %s, %s, %s", p.valueOf("number"), p.valueOf("month"), p.valueOf("year"))
	}
	p.notSubmitted()
	p.look()
	if strings.Contains(p.outline, "selected") || strings.Contains(p.outline, "Test Owner") {
		t.Errorf("the card's details are shown:\n%s", p.outline)
	}
	p.reveal()

	for _, path := range []string{"/pay", "/number"} {
		framed := b.page(s.url("localhost", "/frame?src="+s.url("127.0.0.1", path)))
		b.fails(framed.try("fill_card", args{"card": card}), "No card form")
		b.succeeds(framed.try("fill_card", args{"card": card, "element": framed.ref(`textbox "Number"`)}))
		if value := framed.inPage(true, `document.getElementById("number").value`); value != `"`+cardNumber+`"` {
			t.Errorf("the frame with %s doesn't hold the card", path)
		}
	}

	b.fails(p.try("fill_card", args{"card": "nope"}), "no card with this id")
	plain := b.page(s.url("one.test", "/pay"))
	b.fails(plain.try("fill_card", args{"card": card}), "only for HTTPS")
	b.keepsSecrets()
}

func TestCardNeedsSignIn(t *testing.T) {
	s := startSites(t)
	b := start(t, secretsOn)
	b.saveCard()
	var cards []struct{ Card string }
	b.decode(b.succeeds(b.call("list_cards", nil)), &cards)
	for _, c := range []struct {
		answer, asked string
		isFilled      bool
	}{{"refused", "1", false}, {"accepted", "1", true}, {"turned off", "0", true}} {
		b.signIn(c.answer)
		p := b.page(s.url("localhost", "/pay"))
		result := p.try("fill_card", args{"card": cards[0].Card})
		if c.isFilled {
			b.succeeds(result)
		} else {
			b.fails(result, "didn't sign in")
		}
		if got := p.valueOf("number"); (got == cardNumber) != c.isFilled {
			t.Errorf("%s: the field holds %q", c.answer, got)
		}
		asked := b.js(`return ChromeUtils.importESModule("resource://gre/modules/OSKeyStore.sys.mjs").OSKeyStore.asked`)
		if asked != c.asked {
			t.Errorf("%s: asked %s times", c.answer, asked)
		}
	}
	b.keepsSecrets()
}

func TestEachCardNeedsItsOwnSignIn(t *testing.T) {
	s := startSites(t)
	b := start(t, secretsOn)
	b.saveCard()
	card := b.card()
	b.ownSignIn()
	later := func(p *page) <-chan result {
		done := b.later("fill_card", args{"tab": p.tab, "card": card})
		b.eventually("a sign-in", func() bool { return b.openDialogs() == "1" })
		time.Sleep(500 * time.Millisecond) // until it waits, if the sign-in is another call's
		return done
	}

	one, two := b.page(s.url("localhost", "/pay")), b.page(s.url("127.0.0.1", "/pay"))
	first, second := later(one), later(two)
	b.answerDialog(true)
	b.answerDialog(false)
	b.succeeds(<-first)
	b.fails(<-second, "didn't sign in")
	if one.valueOf("number") != cardNumber || two.valueOf("number") != "" {
		t.Error("the wrong form holds the card")
	}

	b.js(`ChromeUtils.importESModule("resource://gre/modules/OSKeyStore.sys.mjs").OSKeyStore.ensureLoggedIn("for Firefox itself")`)
	second = later(two)
	b.answerDialog(true)
	b.answerDialog(false)
	b.fails(<-second, "didn't sign in")

	b.js(`Object.defineProperty(ChromeUtils.importESModule("resource://gre/modules/OSKeyStore.sys.mjs").OSKeyStore, "isUIBusy", { value: undefined })`)
	b.fails(two.try("fill_card", args{"card": card}), "can't ask for a sign-in")
	if two.valueOf("number") != "" || b.openDialogs() != "0" {
		t.Error("the card was filled without a sign-in of its own")
	}
	b.keepsSecrets()
}

// If a copy of a short value were hidden, an agent could try values until one is.
func TestShortFilledValuesCannotBeGuessed(t *testing.T) {
	s := startSites(t)
	b := start(t, secretsOn)
	b.saveCard()
	guess := func(p *page, field string, values ...string) {
		p.Helper()
		for _, value := range values {
			b.succeeds(p.try("type_text", args{"element": field, "text": value}))
			typed := b.succeeds(p.try("read_text", args{"element": field}))
			b.succeeds(p.try("type_text", args{"element": field, "text": ""}))
			for _, key := range value {
				b.succeeds(p.try("press_key", args{"key": string(key)}))
			}
			pressed := b.succeeds(p.try("read_text", args{"element": field}))
			if strings.Contains(typed+pressed, "(hidden)") {
				t.Errorf("the page confirms %s", value)
			}
		}
	}

	p := b.page(s.url("localhost", "/login"))
	code := p.ref(`textbox "Code"`)
	if output, err := b.fill("731", "--tab", p.tab, "--field", code); err != nil {
		t.Fatal(output)
	}
	if text := b.succeeds(p.try("read_text", args{"element": code})); !strings.Contains(text, "(hidden)") {
		t.Errorf("the filled field reads as %s", text)
	}
	guess(p, p.ref(`textbox "Name"`), "730", "731")

	p = b.page(s.url("localhost", "/plain"))
	p.inPage(false, "void (document.body.innerHTML = `<form>"+strings.Repeat(`<input autocomplete="cc-number" maxlength="4">`, 4)+
		`<input autocomplete="cc-exp-month"><input autocomplete="cc-exp-year"></form><input aria-label="Notes">`+"`)")
	card := b.card()
	b.eventually("the card to be filled", func() bool {
		p.try("fill_card", args{"card": card})
		return strings.Contains(p.inPage(false, `[...document.querySelectorAll("form input")].map(({ value }) => value).join()`), "1111")
	})
	p.look()
	guess(p, p.ref(`textbox "Notes"`), "4111", "1111", "2031")
}

func TestCopiesOfFilledFieldsStayHidden(t *testing.T) {
	s := startSites(t)
	b := start(t, secretsOn)
	hidden := func(p *page, what string) {
		p.Helper()
		p.look()
		text := b.succeeds(p.try("read_text", args{}))
		if strings.Contains(p.outline+text, typed) || strings.Contains(p.outline+text, "4111 1111") {
			t.Errorf("%s: the value is shown", what)
		}
		if !strings.Contains(text, "(hidden)") && what != "button" {
			t.Errorf("%s: the field is missing", what)
		}
	}
	for what, change := range map[string]string{
		"field":   `const field = document.getElementById("code"); field.replaceWith(field.cloneNode())`,
		"form":    `const form = document.getElementById("login"); form.replaceWith(form.cloneNode(true))`,
		"changed": `const field = document.createElement("textarea"); field.value = " " + document.getElementById("code").value.toUpperCase(); document.body.replaceChildren(field)`,
		"button":  `const field = document.getElementById("code").cloneNode(); field.type = "button"; field.removeAttribute("aria-label"); document.body.replaceChildren(field)`,
	} {
		p := b.page(s.url("localhost", "/login"))
		if output, err := b.fill(typed, "--tab", p.tab, "--field", p.ref(`textbox "Code"`)); err != nil {
			t.Fatal(output)
		}
		p.inPage(false, `void (() => { `+change+` })()`)
		hidden(p, what)
	}

	b.saveCard()
	card := b.card()
	p := b.page(s.url("localhost", "/pay"))
	b.succeeds(p.try("fill_card", args{"card": card}))
	p.inPage(false, `void (() => { const field = document.createElement("input"); field.value = "4111 1111 1111 1111"; document.body.replaceChildren(field) })()`)
	hidden(p, "card number")
}

func TestSecretFieldsAreRecognized(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("localhost", "/plain"))
	for field, isHidden := range map[string]bool{
		`name="cardnumber"`:                   true,
		`name="card_number"`:                  true,
		`id="ccNumber"`:                       true,
		`name="payment[cc-exp]"`:              true,
		`name="cvc"`:                          true,
		`id="billingCvv2"`:                    true,
		`name="securityCode"`:                 true,
		`name="userPassword"`:                 true,
		`autocomplete="billing cc-number"`:    true,
		`autocomplete="current-password"`:     true,
		`type="password"`:                     true,
		`name="cc"`:                           false,
		`name="cardnotes"`:                    false,
		`name="account"`:                      false,
		`type="submit" name="reset-password"`: false,
	} {
		p.inPage(false, `void (document.body.innerHTML = '<input `+field+` value="Shown">')`)
		p.look()
		if strings.Contains(p.outline, "Shown") == isHidden {
			t.Errorf("%s: %s", field, p.outline)
		}
	}
}

func TestSecretsAreOffByDefault(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	b.saveLogin("http://localhost:"+s.port, "ann")
	p := b.page(s.url("localhost", "/login"))
	b.fails(p.try("list_logins", args{}), "saved_logins")
	b.fails(p.try("fill_login", args{"username": "ann"}), "saved_logins")
	b.fails(b.call("list_cards", nil), "saved_cards")
	b.fails(p.try("fill_card", args{"card": "x"}), "saved_cards")

	b.configure("full_access = on")
	b.succeeds(p.try("fill_login", args{"username": "ann"}))
	b.succeeds(b.call("list_cards", nil))
	b.configure(allowAll + "\n[localhost]\nsaved_logins = on\nsaved_cards = on")
	b.succeeds(p.try("list_logins", args{}))
	b.succeeds(b.call("list_cards", nil))
	b.configure("[*.one.test]\nsaved_cards = on\n[one.test]\nsaved_cards = off")
	b.succeeds(b.call("list_cards", nil))
}

func TestLockedFirefox(t *testing.T) {
	s := startSites(t)
	b := start(t, secretsOn)
	b.saveLogin("http://localhost:"+s.port, "ann")
	b.saveCard()
	b.lock()
	card := b.card()
	login := b.page(s.url("localhost", "/login"))
	b.fails(login.try("list_logins", args{}), "locked")
	b.fails(login.try("fill_login", args{"username": "ann"}), "locked")
	b.fails(b.page(s.url("localhost", "/pay")).try("fill_card", args{"card": card}), "locked")
	if windows := b.js(`return [...Services.wm.getEnumerator(null)].length`); windows != "1" {
		t.Error("a password prompt opened")
	}
	b.keepsSecrets()
}

func TestFillCommand(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("localhost", "/login"))
	fill := func(value, line string) (string, bool) {
		output, err := b.fill(value, "--tab", p.tab, "--field", p.ref(line))
		return output, err == nil
	}

	for value, want := range map[string]string{typed: typed, typed + "\n": typed, typed + " \r\n": typed + " "} {
		if output, ok := fill(value, `textbox "Code"`); !ok || output != "Filled.\n" {
			t.Fatalf("fill said %q", output)
		}
		if got := p.valueOf("code"); got != want {
			t.Errorf("%q was filled as %q", value, got)
		}
	}
	if output, ok := fill(typed, `textbox "Upper"`); !ok || !strings.Contains(output, "something else") {
		t.Errorf("a changed value was not reported: %q", output)
	}
	for line, reason := range map[string]string{
		`textbox "Emptied"`: "emptied", `textbox "Locked"`: "read-only", `textbox "Rich"`: "can't be filled",
		`button "Log in"`: "not a text field",
	} {
		if output, ok := fill(typed, line); ok || !strings.Contains(output, reason) {
			t.Errorf("%s: %q", line, output)
		}
	}
	for value, reason := range map[string]string{"": "empty", "\n": "empty", typed + "\n\n": "one line", typed + "\xff": "UTF-8"} {
		if output, ok := fill(value, `textbox "Code"`); ok || !strings.Contains(output, reason) {
			t.Errorf("value %q: %q", value, output)
		}
	}
	p.notSubmitted()
	p.reveal()

	for _, arguments := range [][]string{
		{"--tab", p.tab, "--field", "e1", typed},
		{"--tab", p.tab, "--field", "e1", "--value", typed},
		{"--tab", p.tab, "--field", "e1", "--value=" + typed},
		{"--" + typed}, {typed}, {},
	} {
		output, err := b.fill("x", arguments...)
		if err == nil || !strings.Contains(output, "can't be an argument") {
			t.Errorf("fill %q said %q", arguments, output)
		}
	}
	if output, err := b.fill(typed, "--tab", p.tab, "--field", "e999999"); err == nil || !strings.Contains(output, "latest snapshot") {
		t.Errorf("a stale reference: %q", output)
	}
	b.fails(b.call("fill", args{"tab": p.tab, "field": "e1", "value": "x"}), "Unknown tool")

	plain := b.page(s.url("one.test", "/login"))
	if output, err := b.fill(typed, "--tab", plain.tab, "--field", plain.ref(`textbox "Code"`)); err == nil || !strings.Contains(output, "only for HTTPS") {
		t.Errorf("a plain HTTP page: %q", output)
	}
	b.configure("access = never")
	if output, ok := fill(typed, `textbox "Code"`); ok || !strings.Contains(output, "never allow") {
		t.Errorf("a forbidden site: %q", output)
	}
	b.keepsSecrets()

	log, _ := os.ReadFile(b.dir.Log())
	var entry struct{ Tool, Site, Element, Outcome string }
	for line := range strings.Lines(string(log)) {
		if json.Unmarshal([]byte(line), &entry) == nil && entry.Tool == "fill" {
			break
		}
	}
	if entry.Site != "localhost" || !strings.HasSuffix(entry.Element, " input text") || entry.Outcome != "done" {
		t.Errorf("the fill was logged as %+v", entry)
	}
}
