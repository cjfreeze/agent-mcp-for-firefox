package setup

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/program"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/service"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

// printSecret starts the example for the fill command, in PowerShell.
const printSecret = "$env:SITE_PASSWORD"

// configFolder is where this Firefox looks for our files.
func configFolder(firefox string) string { return firefox }

// programPath is where the lasting copy of this program goes.
func programPath() (string, error) {
	data, err := os.UserCacheDir() // This is %LOCALAPPDATA%.
	return filepath.Join(data, app.Name, app.Name+".exe"), err
}

// firefoxFolders lists where Firefox may be installed.
func firefoxFolders() []string {
	var folders []string
	for _, variable := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
		for _, name := range []string{"Mozilla Firefox*", "Firefox Developer Edition*", "Firefox Nightly*"} {
			if parent := os.Getenv(variable); parent != "" {
				matches, _ := filepath.Glob(filepath.Join(parent, name))
				folders = append(folders, matches...)
			}
		}
	}
	return folders
}

func stableFolder(folder string) string { return folder }

// profileRoots lists the folders that may hold a profiles.ini.
func profileRoots() []string {
	config, _ := os.UserConfigDir()
	return []string{filepath.Join(config, `Mozilla\Firefox`)}
}

// makePrivate gives access to the user, the system and administrators, and to
// nobody else. New files in a private folder are private too.
func makePrivate(path string) error {
	user, err := currentUser()
	if err != nil {
		return err
	}
	inherit := ""
	if info, err := os.Stat(path); err != nil {
		return err
	} else if info.IsDir() {
		inherit = "OICI"
	}
	rules := "D:P"
	for _, who := range []string{user.String(), "SY", "BA"} {
		rules += fmt.Sprintf("(A;%s;FA;;;%s)", inherit, who)
	}
	descriptor, err := windows.SecurityDescriptorFromString(rules)
	if err != nil {
		return err
	}
	acl, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func isPrivate(path string) bool {
	user, err := currentUser()
	if err != nil {
		return false
	}
	descriptor, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	acl, _, err := descriptor.DACL()
	if err != nil || acl == nil { // Without a list, everyone has access.
		return false
	}
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return false
		}
		if ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		who := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || !who.Equals(user) &&
			!who.IsWellKnown(windows.WinLocalSystemSid) && !who.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
			return false
		}
	}
	return true
}

// keepOthersOut protects the folder of the program, which runs with
// administrator rights.
func keepOthersOut(folder string) error { return makePrivate(folder) }

func currentUser() (*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return user.User.Sid, nil
}

// elevate runs a program with administrator rights. Windows asks the user. The
// paths travel in variables, so that PowerShell can't misread them.
func elevate(path string, args []string) error {
	const start = `$ErrorActionPreference = 'Stop'
$process = Start-Process -FilePath $env:ELEVATE_PROGRAM -ArgumentList $env:ELEVATE_ARGUMENTS -Verb RunAs -WindowStyle Hidden -Wait -PassThru
exit $process.ExitCode`
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	arguments := windows.ComposeCommandLine(args)
	command := exec.Command(filepath.Join(system, `WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command", start)
	command.Env = append(os.Environ(), "ELEVATE_PROGRAM="+path, "ELEVATE_ARGUMENTS="+arguments)
	if err := command.Run(); err != nil {
		return fmt.Errorf("this step needs administrator rights (%w). Open a Command Prompt with \"Run as administrator\", "+
			"run this there, then try again:\n\n  %s %s\n", err, windows.EscapeArg(path), arguments)
	}
	return nil
}

// replaceProgram stops the service first, because Windows doesn't replace a
// program that is running.
func replaceProgram(from, to string, dir state.Dir) error {
	if err := stopService(dir); err != nil {
		return err
	}
	return os.Rename(from, to)
}

// deleteProgram moves this program away if it is the one to delete. Windows
// allows that while it runs, but not deleting it or moving it to another drive.
func deleteProgram(path string) error {
	if !program.IsCopy(path) {
		return os.Remove(path)
	}
	folder, err := os.MkdirTemp(filepath.Dir(filepath.Dir(path)), app.Name+"-removed-")
	if err != nil {
		return err
	}
	if err := os.Rename(path, filepath.Join(folder, filepath.Base(path))); err != nil {
		os.Remove(folder)
		return err
	}
	fmt.Printf("Windows can't delete a program while it runs, so it was moved to %s. You can delete that folder.\n", folder)
	return nil
}

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func autostartPath() (string, error) { return `HKEY_CURRENT_USER\` + runKey + `\` + app.Name, nil }

func autostartEntry(program string) []byte { return []byte(`"` + program + `" serve`) }

func readAutostart(string) ([]byte, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return nil, err
	}
	defer key.Close()
	entry, _, err := key.GetStringValue(app.Name)
	if err != nil {
		return nil, err
	}
	return []byte(entry), nil
}

func writeAutostart(_ string, entry []byte) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringValue(app.Name, string(entry))
}

func removeAutostart(string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.DeleteValue(app.Name)
}

func hasAutostart() bool { return true }

// isAutostartOn can't see what the user turned off in Task Manager. Where
// Windows keeps that isn't documented.
func isAutostartOn() bool { return true }

func startService(program string, dir state.Dir) error {
	if err := stopService(dir); err != nil {
		return err
	}
	command := exec.Command(program, "serve")
	command.Dir = filepath.Dir(program) // The current folder would stay locked.
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

func stopService(dir state.Dir) error {
	status, err := service.Ask(dir)
	if err != nil {
		return nil // It isn't running.
	}
	process, err := os.FindProcess(status.Process)
	if err != nil {
		return err
	}
	if err := process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("can't stop the service: %w", err)
	}
	_, err = process.Wait()
	return err
}
