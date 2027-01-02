// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package sys

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Exe is what the file of a program ends with.
const Exe = ".exe"

const homeEnv = "USERPROFILE"

func dataDir(getenv func(string) string) string {
	if dir := getenv("LOCALAPPDATA"); dir != "" {
		return dir
	}
	return filepath.Join(getenv(homeEnv), "AppData", "Local")
}

func cacheDir(getenv func(string) string) string { return dataDir(getenv) }

func nobodyReads(err error) bool {
	return errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_NO_DATA)
}

// realPath asks the system where the file opened at path is: filepath.EvalSymlinks goes through no junction.
func realPath(path string) (string, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", &fs.PathError{Op: "open", Path: path, Err: err}
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
		if err != nil {
			return "", &fs.PathError{Op: "realpath", Path: path, Err: err}
		}
		if int(n) < len(buf) {
			return plain(windows.UTF16ToString(buf[:n])), nil
		}
		buf = make([]uint16, n+1)
	}
}

// plain is a path of the system without its prefix \\?\.
func plain(path string) string {
	if rest, ok := strings.CutPrefix(path, `\\?\UNC\`); ok {
		return `\\` + rest
	}
	return strings.TrimPrefix(path, `\\?\`)
}

// isLink: a junction is no fs.ModeSymlink to Go, but an irregular file that os.Readlink reads.
func isLink(path string, st fs.FileInfo) bool {
	if st.Mode()&fs.ModeSymlink != 0 {
		return true
	}
	if st.Mode()&fs.ModeIrregular == 0 {
		return false
	}
	_, err := os.Readlink(path)
	return err == nil
}

// setLink makes link a junction to the folder target: it needs no right that a user has not, as a symbolic link does.
// Where one that is there leads is written over at once, so that there is one at every moment.
func setLink(target, link string) error {
	to, err := absoluteFrom(link, target)
	if err != nil {
		return err
	}
	st, err := os.Lstat(link)
	switch {
	case err == nil && st.Mode()&fs.ModeSymlink != 0:
		// One made by hand.
		if err := os.Remove(link); err != nil {
			return err
		}
	case err == nil && !isLink(link, st):
		return &fs.PathError{Op: "link", Path: link, Err: fs.ErrExist}
	}
	// This user's alone by itself: who may write it could have it lead elsewhere.
	made := mkdirOwn(link) == nil
	if err := writeJunction(link, to); err != nil {
		if made {
			_ = os.Remove(link)
		}
		return &fs.PathError{Op: "link", Path: link, Err: err}
	}
	return nil
}

func writeJunction(link, to string) error {
	name, err := windows.UTF16PtrFromString(link)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	buf := junctionData(to)
	var n uint32
	return windows.DeviceIoControl(h, windows.FSCTL_SET_REPARSE_POINT, &buf[0], uint32(len(buf)), nil, 0, &n, nil)
}

// junctionData is the REPARSE_DATA_BUFFER of a junction to the absolute path to: the path for the system, and the one
// to show, each ended with a 0.
func junctionData(to string) []byte {
	system, shown := utf16.Encode([]rune(`\??\`+to)), utf16.Encode([]rune(to))
	le := binary.LittleEndian
	var path []byte
	for _, text := range [][]uint16{system, shown} {
		for _, c := range append(text, 0) {
			path = le.AppendUint16(path, c)
		}
	}
	var b []byte
	b = le.AppendUint32(b, windows.IO_REPARSE_TAG_MOUNT_POINT)
	b = le.AppendUint16(b, uint16(8+len(path)))
	b = le.AppendUint16(b, 0)
	b = le.AppendUint16(b, 0)
	b = le.AppendUint16(b, uint16(2*len(system)))
	b = le.AppendUint16(b, uint16(2*(len(system)+1)))
	b = le.AppendUint16(b, uint16(2*len(shown)))
	return append(b, path...)
}

// renameFor is how long a rename is tried for: a file is read, or looked at by an antivirus, for less.
const renameFor = 3 * time.Second

func rename(from, to string) error {
	until := time.Now().Add(renameFor)
	for {
		err := os.Rename(from, to)
		if err == nil || !busy(err) || !time.Now().Before(until) {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// busy says whether err may be that a program has the file open.
func busy(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}

func executable(file string) bool { return strings.EqualFold(filepath.Ext(file), Exe) }

func addrInUse(err error) bool { return errors.Is(err, windows.WSAEADDRINUSE) }

// Errno is the error of the system in err, as Go names it on every system; ok is false when it has none.
func Errno(err error) (errno syscall.Errno, ok bool) {
	if !errors.As(err, &errno) {
		return 0, false
	}
	switch errno {
	case windows.ERROR_FILE_NOT_FOUND, windows.ERROR_PATH_NOT_FOUND, windows.ERROR_INVALID_NAME, windows.ERROR_BAD_NETPATH:
		return syscall.ENOENT, true
	case windows.ERROR_ACCESS_DENIED, windows.ERROR_SHARING_VIOLATION:
		return syscall.EACCES, true
	case windows.ERROR_DIRECTORY:
		return syscall.ENOTDIR, true
	case windows.ERROR_TOO_MANY_OPEN_FILES:
		return syscall.EMFILE, true
	case windows.ERROR_DIR_NOT_EMPTY:
		return syscall.ENOTEMPTY, true
	case windows.ERROR_NOT_SAME_DEVICE:
		return syscall.EXDEV, true
	case windows.ERROR_CANT_RESOLVE_FILENAME:
		return syscall.ELOOP, true
	case windows.WSAECONNREFUSED:
		return syscall.ECONNREFUSED, true
	case windows.WSAECONNRESET, windows.WSAECONNABORTED:
		return syscall.ECONNRESET, true
	}
	return errno, true
}

// ---- who may read a file ----

// userSID is this user's SID ("S-1-5-21-…").
func userSID() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}

// private is the security of what is this user's alone, and the system's (SYSTEM): who may open it, and nobody that the
// folder above adds (P). An administrator can take any file all the same, as root can.
func private(ace string) (*windows.SECURITY_DESCRIPTOR, error) {
	sid, err := userSID()
	if err != nil {
		return nil, err
	}
	return windows.SecurityDescriptorFromString("D:P" + strings.ReplaceAll(ace, "@", sid) + strings.ReplaceAll(ace, "@", "SY"))
}

const (
	fileACE   = "(A;;FA;;;@)"
	folderACE = "(A;OICI;FA;;;@)"
	objectACE = "(A;;GA;;;@)"
)

func attributes(sd *windows.SECURITY_DESCRIPTOR) *windows.SecurityAttributes {
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
}

func mkdirAll(dir string) error {
	st, err := os.Stat(dir)
	if err == nil {
		if !st.IsDir() {
			return &fs.PathError{Op: "mkdir", Path: dir, Err: syscall.ENOTDIR}
		}
		return nil
	}
	if parent := filepath.Dir(dir); parent != dir {
		if err := mkdirAll(parent); err != nil {
			return err
		}
	}
	if err := mkdirOwn(dir); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return &fs.PathError{Op: "mkdir", Path: dir, Err: err}
	}
	return nil
}

// mkdirOwn makes the folder dir, this user's alone from the start.
func mkdirOwn(dir string) error {
	sd, err := private(folderACE)
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	return windows.CreateDirectory(name, attributes(sd))
}

const changeDACL = windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION

func ownDir(dir string) error {
	if err := mkdirAll(dir); err != nil {
		return err
	}
	if sd, err := securityOf(dir, 0); err == nil && !letsIn(sd, anyRight, true) {
		if control, _, err := sd.Control(); err == nil && control&windows.SE_DACL_PROTECTED != 0 {
			return nil
		}
	}
	sd, err := private(folderACE)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, changeDACL, nil, nil, dacl, nil); err != nil {
		return &fs.PathError{Op: "chmod", Path: dir, Err: err}
	}
	return nil
}

// securityOf is whose path is, and who may open it. With FILE_FLAG_OPEN_REPARSE_POINT, of a link itself.
func securityOf(path string, flags uint32) (*windows.SECURITY_DESCRIPTOR, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.READ_CONTROL, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|flags, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	defer windows.CloseHandle(h)
	return windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
}

// trusted says whether who is this user, the system or the administrators, who can take any file all the same.
func trusted(who *windows.SID) bool {
	if who == nil {
		return false
	}
	switch sid := who.String(); sid {
	// SYSTEM, the administrators, and the installer of Windows (TrustedInstaller).
	case "S-1-5-18", "S-1-5-32-544", "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464":
		return true
	default:
		me, err := userSID()
		return err == nil && sid == me
	}
}

// ownedByThisUser says whether the owner, who can always change who may open it, is not another user.
func ownedByThisUser(sd *windows.SECURITY_DESCRIPTOR) bool {
	owner, _, err := sd.Owner()
	return err == nil && trusted(owner)
}

const (
	anyRight = ^windows.ACCESS_MASK(0)
	// replaceRights, on a folder, are to remove or rename what is in it, whoever may open that, and to give oneself
	// this right.
	replaceRights = fileDeleteChild | windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_ALL

	fileDeleteChild = 0x40
)

// letsIn says whether sd gives one of rights to another than the trusted; with made, also on what is made in the
// folder only.
func letsIn(sd *windows.SECURITY_DESCRIPTOR, rights windows.ACCESS_MASK, made bool) bool {
	dacl, _, err := sd.DACL()
	// No list at all lets everybody in.
	if err != nil || dacl == nil {
		return true
	}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(dacl, i, &ace) != nil {
			return true
		}
		switch {
		case ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE, !made && ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0:
		case ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE:
			// Of a kind that files have not as a rule: where its user stands differs.
			return true
		case ace.Mask&rights != 0 && !trusted((*windows.SID)(unsafe.Pointer(&ace.SidStart))):
			return true
		}
	}
	return false
}

// Own says whether path (a link itself) is this user's, and lets in nobody but this user, the system and the
// administrators.
func Own(path string) (bool, error) {
	sd, err := securityOf(path, windows.FILE_FLAG_OPEN_REPARSE_POINT)
	if err != nil {
		return false, err
	}
	return ownedByThisUser(sd) && !letsIn(sd, anyRight, true), nil
}

// Others is another than this user, the system and the administrators whose path is, or whom it lets in, or what is made in
// it: the first there is, by name and SID; "" for none.
func Others(path string) (string, error) {
	sd, err := securityOf(path, 0)
	if err != nil {
		return "", err
	}
	me, err := userSID()
	if err != nil {
		return "", err
	}
	other := func(who *windows.SID) bool {
		sid := who.String()
		return sid != me && sid != "S-1-5-18" && sid != "S-1-5-32-544"
	}
	if owner, _, err := sd.Owner(); err != nil {
		return "", err
	} else if other(owner) {
		return accountOf(owner), nil
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return "everybody", nil
	}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return "", err
		}
		switch ace.Header.AceType {
		case windows.ACCESS_DENIED_ACE_TYPE:
		case windows.ACCESS_ALLOWED_ACE_TYPE:
			if who := (*windows.SID)(unsafe.Pointer(&ace.SidStart)); other(who) {
				return accountOf(who), nil
			}
		default:
			// Of a kind that files have not as a rule: where its user stands differs.
			return "somebody, by a rule that gasho-hub does not know", nil
		}
	}
	return "", nil
}

func accountOf(who *windows.SID) string {
	name, domain, _, err := who.LookupAccount("")
	if err != nil {
		return who.String()
	}
	if domain != "" {
		name = domain + `\` + name
	}
	return fmt.Sprintf("%s (%s)", name, who)
}

// OthersMayReplace says whether other users may remove or rename what is in the folder dir, though they may not open it:
// put a program of theirs in the place of one of this user's.
func OthersMayReplace(dir string) (bool, error) {
	sd, err := securityOf(dir, 0)
	if err != nil {
		return false, err
	}
	return !ownedByThisUser(sd) || letsIn(sd, replaceRights, false), nil
}

func ownFiles(files []string) error {
	for _, f := range files {
		if sd, err := securityOf(filepath.Dir(f), 0); err == nil && !letsIn(sd, anyRight, true) {
			continue
		}
		made, err := openOwn(f, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE)
		if err != nil {
			return err
		}
		made.Close()
	}
	return nil
}

// openOwn opens file to read and write, made this user's alone when it is not there, or not so yet. One of another user,
// who could open it still, is refused.
func openOwn(file string, share uint32) (*os.File, error) {
	sd, err := private(fileACE)
	if err != nil {
		return nil, err
	}
	f, err := open(file, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.WRITE_DAC, share, windows.OPEN_ALWAYS, attributes(sd))
	if err != nil {
		return nil, err
	}
	err = func() error {
		h := windows.Handle(f.Fd())
		now, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			return err
		}
		if !ownedByThisUser(now) {
			return errors.New("the file is another user's")
		}
		if !letsIn(now, anyRight, true) {
			return nil
		}
		dacl, _, err := sd.DACL()
		if err != nil {
			return err
		}
		return windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, changeDACL, nil, nil, dacl, nil)
	}()
	if err != nil {
		f.Close()
		return nil, &fs.PathError{Op: "open", Path: file, Err: err}
	}
	return f, nil
}

// ---- files in use ----

// open opens path, with what others may do with it meanwhile, and who may open it when it is made.
func open(path string, access, share, how uint32, made *windows.SecurityAttributes) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, access, share, made, how, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// removeTree has a look at each file first: one that a program runs from, or has open, cannot be opened to be written
// alone. The folder is then renamed, so that one that is removed only in part is never taken for a whole one.
func removeTree(path string) error {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		f, err := open(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, windows.OPEN_EXISTING, nil)
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			// A file that is read only is removed all the same.
			if st, e := d.Info(); e == nil && st.Mode().Perm()&0o200 == 0 {
				return nil
			}
		}
		if err != nil {
			return err
		}
		return f.Close()
	})
	if err != nil {
		return err
	}
	aside := filepath.Join(filepath.Dir(path), ".removing-"+filepath.Base(path))
	_ = os.RemoveAll(aside)
	if err := rename(path, aside); err != nil {
		return err
	}
	return os.RemoveAll(aside)
}

// holdFor is how long Hold tries: held has the file open for a moment.
const holdFor = 300 * time.Millisecond

func hold(file string) (*os.File, error) {
	until := time.Now().Add(holdFor)
	for {
		f, err := openOwn(file, windows.FILE_SHARE_READ)
		if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return f, err
		}
		if !time.Now().Before(until) {
			return nil, ErrHeld
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func held(file string) bool {
	f, err := open(file, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, windows.OPEN_EXISTING, nil)
	if err != nil {
		return errors.Is(err, windows.ERROR_SHARING_VIOLATION)
	}
	f.Close()
	return false
}
