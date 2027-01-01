// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package installer

import (
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/keeper"
	"github.com/4rtofl/Gasho.Hub/go/internal/selfupdate"
	"github.com/4rtofl/Gasho.Hub/go/internal/service"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// Who may open what of gasho-hub's folder, where the user chose one (GASHO_HUB_HOME) and where not
// (4rtofl/Gasho.Hub#469 5).

const (
	users    = "S-1-5-32-545"
	everyone = "S-1-1-0"
	system   = "S-1-5-18"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, file, text string) string {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(file), 0o755))
	must(t, os.WriteFile(file, []byte(text), 0o644))
	return file
}

// grant lets who into the folder dir and what is in it, as `icacls` does by hand.
func grant(t *testing.T, dir, who, rights string) {
	t.Helper()
	if out, err := exec.Command("icacls", dir, "/grant", "*"+who+":(OI)(CI)"+rights).CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v: %s", err, out)
	}
}

// securityOf is who may open path: of a link, the link itself.
func securityOf(t *testing.T, path string) *windows.SECURITY_DESCRIPTOR {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	must(t, err)
	h, err := windows.CreateFile(name, windows.READ_CONTROL, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	defer windows.CloseHandle(h)
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	must(t, err)
	return sd
}

// alone fails the test for each of paths that lets in another than this user and the system.
func alone(t *testing.T, paths ...string) {
	t.Helper()
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	must(t, err)
	for _, path := range paths {
		dacl, _, err := securityOf(t, path).DACL()
		if err != nil || dacl == nil {
			t.Errorf("%s lets in everybody (%v)", path, err)
			continue
		}
		for i := range uint32(dacl.AceCount) {
			var ace *windows.ACCESS_ALLOWED_ACE
			must(t, windows.GetAce(dacl, i, &ace))
			if who := (*windows.SID)(unsafe.Pointer(&ace.SidStart)); !who.Equals(me.User.Sid) && who.String() != system {
				t.Errorf("%s lets in %s", path, who)
			}
		}
	}
}

// tree is every file and folder in dir, and dir, with who may open it and what it holds.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	must(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out[path] = securityOf(t, path).String()
		if d.Type().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			out[path] += " " + string(b)
		}
		return nil
	}))
	return out
}

// same fails the test when what was in the folder (tree) is not there as it was.
func same(t *testing.T, dir string, before map[string]string) {
	t.Helper()
	now := tree(t, dir)
	for path, was := range before {
		if now[path] != was {
			t.Errorf("%s was\n  %s\nand is\n  %s", path, was, now[path])
		}
	}
}

// home gives the test a user's folders of its own, and root as GASHO_HUB_HOME.
func home(t *testing.T, root string) (local string, l install.Layout, own func() error) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "利用者 の")
	local = filepath.Join(dir, "AppData", "Local")
	must(t, os.MkdirAll(local, 0o755))
	for k, v := range map[string]string{"USERPROFILE": dir, "LOCALAPPDATA": local, "XDG_DATA_HOME": "", "GASHO_HUB_HOME": root} {
		t.Setenv(k, v)
	}
	l = install.LayoutOf()
	cfg, err := config.FromEnv()
	must(t, err)
	return local, l, func() error { return ownFolders(l, cfg) }
}

// shared is a folder that the users of the machine use together, with files in it.
func shared(t *testing.T, rights string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "共有 の フォルダー")
	must(t, os.Mkdir(dir, 0o755))
	grant(t, dir, users, rights)
	write(t, filepath.Join(dir, "notes.txt"), "notes")
	write(t, filepath.Join(dir, "build.tmp"), "of another program")
	write(t, filepath.Join(dir, "tools", "a.txt"), "a")
	return dir
}

// put puts in l all that gasho-hub puts there, and returns it.
func put(t *testing.T, l install.Layout) []string {
	t.Helper()
	from := t.TempDir()
	for _, name := range []string{install.Program, install.Keeper, install.PluginHost} {
		write(t, filepath.Join(from, name), name)
	}
	dir, err := PlaceRelease(l, "1.0.0", from)
	must(t, err)
	file, err := serviceFile()
	must(t, err)
	text, err := ServiceText(install.Managed("1.0.0"), l)
	must(t, err)
	// Twice, for the one before (.bak).
	for _, s := range []string{strings.Replace(text, "{", "{ ", 1), text} {
		_, err := service.WriteFile(file, s)
		must(t, err)
	}
	must(t, selfupdate.SwitchTo(l, "1.0.0"))
	for _, f := range []string{l.UpdateFile, l.TrialFile, l.RollbackFile, l.LastErrorFile} {
		must(t, selfupdate.WriteJSON(f, map[string]any{"at": 1}))
	}
	log := filepath.Join(l.Root, keeper.LogFile)
	w := keeper.NewLog(log, 5)
	for range 2 {
		_, err := w.Write([]byte("said\n"))
		must(t, err)
	}
	must(t, w.Close())
	pid := filepath.Join(l.Root, keeper.PidFile)
	held, err := sys.Hold(pid)
	must(t, err)
	must(t, held.Close())
	return []string{
		l.Versions, dir, install.BinaryIn(dir), filepath.Join(dir, install.Keeper), install.PluginHostIn(dir), l.Current,
		file, file + ".bak", l.UpdateFile, l.TrialFile, l.RollbackFile, l.LastErrorFile, log, log + ".1", pid,
	}
}

// The folder the user chose, and what was in it, stay as they were; what gasho-hub puts there is this user's alone by
// itself: its programs, what starts them and its log.
func TestAFolderTheUserChoseKeepsWhoMayOpenIt(t *testing.T) {
	root := shared(t, "M")
	before := tree(t, root)
	local, l, own := home(t, root)
	must(t, own())
	same(t, root, before)
	made := put(t, l)
	same(t, root, before)
	alone(t, made...)
	// Installed again.
	must(t, own())
	same(t, root, before)
	alone(t, made...)
	// Gasho's own folders are, all the same.
	alone(t, filepath.Join(local, "gasho"), filepath.Join(install.HomeDir(), ".config", "gasho"))
}

// Gasho's own folder, and one that gasho-hub makes where the user chose, are this user's alone, with what is in them.
func TestGashosFolderIsThisUsersAlone(t *testing.T) {
	for name, chosen := range map[string]func(local string) string{
		"not chosen":             func(string) string { return "" },
		"chosen, where it is":    func(local string) string { return filepath.Join(local, "gasho", "hub") },
		"chosen, as another one": func(string) string { return filepath.Join(shared(t, "M"), "new", "hub") },
	} {
		t.Run(name, func(t *testing.T) {
			local, _, _ := home(t, "")
			root := chosen(local)
			t.Setenv("GASHO_HUB_HOME", root)
			l := install.LayoutOf()
			var old []string
			if strings.HasPrefix(l.Root, local) {
				// There before, and open to others.
				must(t, os.MkdirAll(l.Root, 0o755))
				grant(t, filepath.Join(local, "gasho"), users, "M")
				grant(t, l.Root, users, "M")
				old = append(old, write(t, filepath.Join(l.Root, "old.txt"), "old"))
			}
			must(t, ownFolders(l, config.Config{}))
			alone(t, append(old, filepath.Dir(l.Root), l.Root)...)
			alone(t, put(t, l)...)
		})
	}
}

// Where others could put another program in the place of gasho-hub's, or where another program has the names that
// gasho-hub uses, it is refused, and nothing changes.
func TestAChosenFolderThatCannotBeUsedIsRefused(t *testing.T) {
	for name, make := range map[string]func(t *testing.T) string{
		"others may replace what is in it": func(t *testing.T) string { return shared(t, "F") },
		"versions of another program": func(t *testing.T) string {
			dir := shared(t, "M")
			write(t, filepath.Join(dir, "versions", "1.2.0", "tool.exe"), "tool")
			return dir
		},
		"service.json of another program": func(t *testing.T) string {
			dir := shared(t, "M")
			write(t, filepath.Join(dir, "service.json"), `{"name":"tool"}`)
			return dir
		},
		"update.json of another program": func(t *testing.T) string {
			dir := shared(t, "M")
			write(t, filepath.Join(dir, "update.json"), `{}`)
			return dir
		},
		"a gasho-hub that others may write": func(t *testing.T) string {
			dir := shared(t, "M")
			write(t, filepath.Join(dir, "versions", "1.2.0", install.Program), "planted")
			return dir
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := make(t)
			before := tree(t, root)
			_, _, own := home(t, root)
			if err := own(); err == nil {
				t.Error("it is not refused")
			} else if !strings.Contains(err.Error(), root) {
				t.Errorf("it does not say which folder: %v", err)
			}
			if now := tree(t, root); !maps.Equal(now, before) {
				t.Errorf("it changed: %q", slices.Sorted(maps.Keys(now)))
			}
		})
	}
}

// Uninstalled, what gasho-hub put in the folder is gone, and nothing else.
func TestUninstallLeavesWhatIsNotGashoHubs(t *testing.T) {
	root := shared(t, "M")
	before := tree(t, root)
	_, l, own := home(t, root)
	must(t, own())
	put(t, l)
	// What an update cut off left.
	write(t, l.TrialFile+".12.tmp", "")
	must(t, os.Mkdir(filepath.Join(l.Versions, ".1.0.1-12-abc"), 0o755))
	must(t, removeLayout(l))
	if now := tree(t, root); !maps.Equal(now, before) {
		t.Errorf("left: %q; before: %q", slices.Sorted(maps.Keys(now)), slices.Sorted(maps.Keys(before)))
	}
}

// Of another program that has the names gasho-hub uses, nothing is removed.
func TestUninstallOfAFolderWithoutGashoHubRemovesNothing(t *testing.T) {
	root := shared(t, "M")
	for _, f := range []string{"versions/1.2.0/tool.exe", "current/tool.exe", "service.json", "update.json", "service.pid"} {
		write(t, filepath.Join(root, filepath.FromSlash(f)), "{}")
	}
	before := tree(t, root)
	_, l, _ := home(t, root)
	must(t, removeLayout(l))
	if now := tree(t, root); !maps.Equal(now, before) {
		t.Errorf("left: %q; before: %q", slices.Sorted(maps.Keys(now)), slices.Sorted(maps.Keys(before)))
	}
}
