//go:build windows

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Eigene Daten schützen; bei Reparse-Punkten oder nicht verifizierbaren ACLs abbrechen.
func schuetzeOrdner(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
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
	return filepath.WalkDir(path, func(name string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		p, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return err
		}
		attrs, err := windows.GetFileAttributes(p)
		if err != nil {
			return err
		}
		if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return errors.New("Datenpfad enthält einen Reparse-Punkt")
		}
		if err := windows.SetNamedSecurityInfo(name, windows.SE_FILE_OBJECT,
			windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
			owner, nil, acl, nil); err != nil {
			return err
		}
		actual, err := windows.GetNamedSecurityInfo(name, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			return err
		}
		actualOwner, _, err := actual.Owner()
		if err != nil || actualOwner.String() != owner.String() {
			return errors.New("Datenbesitzer nicht bestätigt")
		}
		actualACL, _, err := actual.DACL()
		if err != nil || actualACL == nil {
			return errors.New("Daten-ACL fehlt")
		}
		expectedBytes := unsafe.Slice((*byte)(unsafe.Pointer(acl)), int(*(*uint16)(unsafe.Add(unsafe.Pointer(acl), 2))))
		actualBytes := unsafe.Slice((*byte)(unsafe.Pointer(actualACL)), int(*(*uint16)(unsafe.Add(unsafe.Pointer(actualACL), 2))))
		if !bytes.Equal(expectedBytes, actualBytes) {
			return errors.New("Daten-ACL nicht bestätigt")
		}
		return nil
	})
}
