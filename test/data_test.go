package test

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSwitchedOffTools(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/form"))
	calls := []struct {
		tool, setting string
		args          args
	}{
		{"upload_file", "file_upload", args{"element": p.ref(`file upload "File"`), "path": "/etc/hostname"}},
		{"run_script", "run_scripts", args{"code": "document.title = 'changed'"}},
		{"record_responses", "network_responses", args{}},
		{"read_responses", "network_responses", args{}},
	}
	for _, c := range calls {
		b.fails(p.try(c.tool, c.args), "The setting is "+c.setting)
	}
	if title := p.inPage(false, "document.title"); title != `"Form"` {
		t.Errorf("the title is %s", title)
	}
}

func TestUpload(t *testing.T) {
	s := startSites(t)
	b := start(t, "")
	b.watchUI()
	parent := b.TempDir()
	folder := filepath.Join(parent, "shared")
	check(t, os.MkdirAll(filepath.Join(folder, "deep"), 0o700))
	inside, outside := filepath.Join(folder, "deep", "é.txt"), filepath.Join(parent, "outside.txt")
	b.write(inside, unusual)
	b.write(outside, "outside")
	check(t, os.Symlink(outside, filepath.Join(folder, "link.txt")))
	check(t, os.Symlink(parent, filepath.Join(folder, "up")))

	b.configure(allowAll + "\nfile_upload = on")
	p := b.page(s.url("one.test", "/form"))
	field := p.ref(`file upload "File"`)
	b.fails(p.try("upload_file", args{"element": field, "path": inside}), "No folder is set")

	b.configure(allowAll + "\nfile_upload = on\nupload_folder = " + folder)
	for _, path := range []string{
		outside, folder + "/../outside.txt", folder + "/link.txt", folder + "/up/outside.txt", folder + "/missing.txt",
		folder + "-other", "shared/deep/é.txt", b.dir.Token(), "",
	} {
		b.fails(p.try("upload_file", args{"element": field, "path": path}), "There is no file")
	}
	b.fails(p.try("upload_file", args{"element": field, "path": folder + "/deep"}), "is not a file")
	if files := p.inPage(false, "document.getElementById('file').files.length"); files != "0" {
		t.Fatalf("%s files were given", files)
	}

	for line, id := range map[string]string{`file upload "File"`: "file", `button "Attach"`: "hidden", `file upload "Several"`: "several"} {
		var file struct {
			Name string
			Size int
		}
		b.decode(b.succeeds(p.try("upload_file", args{"element": p.ref(line), "path": inside})), &file)
		if file.Name != "é.txt" || file.Size != len(unusual) {
			t.Errorf("%s: %+v", line, file)
		}
		if text := p.inPage(false, "document.getElementById('"+id+"').files[0].text()"); text != quote(unusual) {
			t.Errorf("%s: the page read %s", line, text)
		}
		if log := p.inPage(false, "log.join()"); !strings.Contains(log, "input true "+id+",change true "+id) {
			t.Errorf("%s: the page saw %s", line, log)
		}
	}
	b.fails(p.try("upload_file", args{"element": p.ref(`button "Later"`), "path": inside}), "didn't ask for a file")

	b.configure("full_access = on")
	b.succeeds(p.try("upload_file", args{"element": field, "path": outside}))
	b.fails(p.try("upload_file", args{"element": field, "path": b.dir.Token()}), "There is no file")
	b.cacheIn(folder)
	b.fails(p.try("upload_file", args{"element": field, "path": inside}), "There is no file")
	b.cacheIn(unreachable(t))
	b.fails(p.try("upload_file", args{"element": field, "path": outside}), "There is no file")
	b.cacheIn(filepath.Join(parent, "missing"))
	b.succeeds(p.try("upload_file", args{"element": field, "path": outside}))
	if opened := b.opened(); opened != "" {
		t.Errorf("Firefox opened %s", opened)
	}
}

// cacheIn changes where Firefox says that it keeps cached pages.
func (b *browser) cacheIn(folder string) {
	b.Helper()
	b.js(`
		const { FileUtils } = ChromeUtils.importESModule("resource://gre/modules/FileUtils.sys.mjs");
		Services.dirsvc.undefine("ProfLD");
		Services.dirsvc.set("ProfLD", new FileUtils.File(args[0]));
	`, folder)
}

func quote(text string) string {
	quoted, _ := json.Marshal(text)
	return string(quoted)
}

func TestRunScript(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\nrun_scripts = on")
	p := b.page(s.url("one.test", "/controls"))
	for code, want := range map[string]string{
		"return document.title":                               `"Controls"`,
		"return " + quote(unusual):                            quote(unusual),
		"return [log.length, { a: null }]":                    `[0,{"a":null}]`,
		"return await Promise.resolve(5) //":                  `5`,
		"return [typeof ChromeUtils, typeof Services].join()": `"undefined,undefined"`,
		"window.mine = 1":                                     "",
	} {
		var answer struct{ Result json.RawMessage }
		b.decode(b.succeeds(p.try("run_script", args{"code": code})), &answer)
		if string(answer.Result) != want {
			t.Errorf("%s returned %s", code, answer.Result)
		}
	}
	if mine := p.inPage(false, "window.mine"); mine != "1" {
		t.Errorf("the page has %s", mine)
	}
	b.fails(p.try("run_script", args{"code": "throw new TypeError('no')"}), "TypeError: no")
	b.fails(p.try("run_script", args{"code": "return ("}), "didn't run")
	b.fails(p.try("run_script", args{"code": "return 'x'.repeat(1000001)"}), "Return less")
	b.fails(p.try("run_script", args{"code": "return await (await fetch('file:///etc/hostname')).text()"}), "TypeError")

	if o := p.does("run_script", args{"code": "document.title = prompt('Name?')"}); o.Dialog == "" {
		t.Errorf("no dialog: %+v", o)
	}
	b.succeeds(p.try("handle_dialog", args{"action": "accept", "text": "Ann"}))
	b.eventually("the script to go on", func() bool { return p.inPage(false, "document.title") == `"Ann"` })

	if o := p.does("run_script", args{"code": "location = '/other'"}); !strings.HasSuffix(o.Address, "/other") {
		t.Errorf("after a navigation: %+v", o)
	}

	framed := b.page(s.url("one.test", "/frame?src="+s.url("two.test", "/controls")))
	b.eventually("the frame", func() bool { framed.look(); return strings.Contains(framed.outline, `"Press"`) })
	o := framed.succeeds(framed.try("run_script", args{"element": framed.ref(`button "Press"`), "code": "return location.hostname"}))
	if !strings.Contains(o, `"two.test"`) {
		t.Errorf("in the frame: %s", o)
	}
	b.configure(allowAll + "\nrun_scripts = on\n[one.test]\nrun_scripts = off")
	b.fails(framed.try("run_script", args{"element": framed.ref(`button "Press"`), "code": "return 1"}), "run_scripts")

	b.configure(allowAll + "\nrun_scripts = on")
	p.inPage(false, "(() => { window.gate = new Promise((open) => { window.openGate = open; }); })()")
	stopped := p.later("run_script", args{"tab": p.tab, "code": `
		fetch("/slow");
		await gate;
		document.title = "Late"`})
	b.eventually("the script to run", func() bool { return s.saw("one.test/slow") })
	b.configure(allowAll)
	b.stopped(stopped, "run_scripts")
	p.inPage(false, "openGate()")
	if title := p.inPage(false, "document.title"); title != `"Other"` {
		t.Errorf("a stopped script changed the title to %s", title)
	}
}

type response struct {
	Number         int
	Address, Note  string
	Status, Size   int
	Headers        [][2]string
	Encoding, Type string
	body           string
}

func (p *page) responses() (list struct {
	Responses    []response
	Not_recorded map[string]string
	Note         string
}) {
	p.Helper()
	p.decode(p.succeeds(p.try("read_responses", args{})), &list)
	return list
}

func (p *page) response(address string) response {
	p.Helper()
	for _, r := range p.responses().Responses {
		if strings.HasSuffix(r.Address, address) {
			text := p.succeeds(p.try("read_responses", args{"response": r.Number}))
			about, body, _ := strings.Cut(text, "\n")
			p.decode(about, &r)
			r.body = body
			return r
		}
	}
	p.Fatalf("no response from %s", address)
	return response{}
}

func TestResponses(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\nnetwork_responses = on\n[two.test]\naccess = never\n[sub.two.test]\nnetwork_responses = off")
	p := b.page(s.url("one.test", "/plain"))
	b.fails(p.try("read_responses", args{}), "record_responses")
	fetch := func(address string) string {
		t.Helper()
		return p.inPage(false, `fetch("`+address+`").then((r) => r.bytes()).then((bytes) => bytes.toBase64(), String)`)
	}
	fetch("/data/text")
	b.succeeds(p.try("record_responses", args{}))
	b.succeeds(p.try("navigate", args{"address": s.url("one.test", "/redirect?to=/other")}))
	for path, body := range data {
		if got := fetch(path); got != quote(base64.StdEncoding.EncodeToString(body)) {
			t.Errorf("the page got something else from %s", path)
		}
	}
	fetch(s.url("two.test", "/data/text"))
	fetch(s.url("sub.two.test", "/data/bytes"))

	if r := p.response("/redirect?to=/other"); r.Status != 302 || r.Note != "" {
		t.Errorf("redirect: %+v", r)
	}
	if r := p.response("test:" + s.port + "/other"); r.Status != 200 || !strings.Contains(r.body, "<p>Other") {
		t.Errorf("page: %+v", r)
	}
	for _, path := range []string{"/data/text", "/data/text.gz"} {
		if r := p.response(path); r.body != unusual || r.Encoding != "text" || r.Note != "" {
			t.Errorf("%s: %+v", path, r)
		}
	}
	r := p.response("/data/bytes")
	if body, err := base64.StdEncoding.DecodeString(r.body); err != nil || string(body) != string(data["/data/bytes"]) || r.Encoding != "base64" {
		t.Errorf("bytes: %+v", r)
	}
	if r := p.response("/data/big"); r.body != string(data["/data/big"][:1_000_000]) || !strings.Contains(r.Note, "cut") {
		t.Errorf("big: %d bytes, %s", len(r.body), r.Note)
	}
	list := p.responses()
	if list.Not_recorded["two.test"] == "" || !strings.Contains(list.Not_recorded["sub.two.test"], "network_responses") {
		t.Errorf("not recorded: %v", list.Not_recorded)
	}
	list.Responses = slices.DeleteFunc(list.Responses, func(r response) bool { return strings.HasSuffix(r.Address, "/favicon.ico") })
	if len(list.Responses) != 6 {
		t.Errorf("%d responses: %+v", len(list.Responses), list.Responses)
	}
	all := b.traffic.String()
	if strings.Contains(all, "-secret") || !strings.Contains(all, "kept") {
		t.Error("wrong headers")
	}

	b.succeeds(p.try("record_responses", args{"address": "bytes"}))
	fetch("/data/text")
	fetch("/data/bytes")
	if list := p.responses(); len(list.Responses) != 1 {
		t.Errorf("filtered: %+v", list)
	}
	b.configure(allowAll + "\nnetwork_responses = on")
	b.succeeds(p.try("record_responses", args{}))
	fetch(s.url("two.test", "/data/text"))
	fetch(s.url("sub.two.test", "/data/bytes"))
	b.configure(allowAll + "\nnetwork_responses = on\n[*.two.test]\nnetwork_responses = off")
	if list := p.responses(); len(list.Responses) != 0 || len(list.Not_recorded) != 2 || list.Not_recorded["sub.two.test"] == "" {
		t.Errorf("after a change: %+v", list)
	}
	b.configure("enabled = off")
	b.fails(p.try("read_responses", args{}), "turned agent access off")
	b.configure(allowAll + "\nnetwork_responses = on")
	b.fails(p.try("read_responses", args{}), "record_responses")
}
