package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func repositoryCacheParent() string {
	return filepath.Join(os.TempDir(), ".loopforge-repository-cache")
}

// Create the directory with its final ACL. Existing directories must have the
// same owner and a private inheritable ACL before their contents can be reused.
func ensureRunnerDirectory(dir string, _ os.FileMode) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sid := user.User.Sid
	sd, err := windows.SecurityDescriptorFromString("O:" + sid.String() + "D:P(A;OICI;FA;;;" + sid.String() + ")")
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	if err = windows.CreateDirectory(name, &sa); err == nil {
		return nil
	} else if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	return verifyPrivateRunnerDirectory(dir, name, sid)
}

func verifyPrivateRunnerDirectory(dir string, name *uint16, sid *windows.SID) error {
	attrs, err := windows.GetFileAttributes(name)
	if err != nil {
		return err
	}
	if attrs&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("expected a Runner directory at %s", dir)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	control, _, err := sd.Control()
	if err != nil {
		return err
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if control&windows.SE_DACL_PROTECTED == 0 || owner == nil || !owner.Equals(sid) || acl == nil || acl.AceCount != 1 || windows.GetAce(acl, 0, &ace) != nil ||
		ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags != windows.OBJECT_INHERIT_ACE|windows.CONTAINER_INHERIT_ACE ||
		!(*windows.SID)(unsafe.Pointer(&ace.SidStart)).Equals(sid) {
		return fmt.Errorf("directory must be private and owned by the Runner: %s", dir)
	}
	return nil
}

func makePrivateDependencyCacheDirectory(path string) error {
	return ensureRunnerDirectory(path, 0700)
}

func privateDependencyCacheDirectory(path string, info os.FileInfo) bool {
	if !info.IsDir() {
		return false
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	name, err := windows.UTF16PtrFromString(path)
	return err == nil && verifyPrivateRunnerDirectory(path, name, user.User.Sid) == nil
}
