//go:build windows

package folders

import (
	"context"
	"os"
	"runtime"
	"syscall"

	"golang.org/x/sys/windows"
)

var (
	kernel32           = windows.NewLazySystemDLL("kernel32.dll")
	getThreadErrorMode = kernel32.NewProc("GetThreadErrorMode")
	setThreadErrorMode = kernel32.NewProc("SetThreadErrorMode")
)

func platformNode(name string, info os.FileInfo) Node {
	node := Node{Name: name, Directory: info.IsDir()}
	if data, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		node.Directory = data.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
		node.Hidden = data.FileAttributes&windows.FILE_ATTRIBUTE_HIDDEN != 0
		node.Reparse = data.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
	}
	return node
}

func platformDrives(ctx context.Context) []Location {
	result := []Location{}
	// Unready removable media must return an error without a native message box.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mode, _, _ := getThreadErrorMode.Call()
	if ok, _, _ := setThreadErrorMode.Call(mode|windows.SEM_FAILCRITICALERRORS, 0); ok == 0 {
		return result
	}
	defer setThreadErrorMode.Call(mode, 0)
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return result
	}
	for letter := 0; letter < 26 && ctx.Err() == nil; letter++ {
		if mask&(1<<letter) == 0 {
			continue
		}
		if drive, ok := readyDrive(string(rune('A'+letter)) + ":\\"); ok {
			result = append(result, drive)
		}
	}
	return result
}

func readyDrive(path string) (Location, bool) {
	root, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return Location{}, false
	}
	var label [261]uint16
	if windows.GetVolumeInformation(root, &label[0], uint32(len(label)), nil, nil, nil, nil, 0) != nil {
		return Location{}, false
	}
	drive := Location{Name: windows.UTF16ToString(label[:]), Path: path, Kind: "fixed"}
	switch windows.GetDriveType(root) {
	case windows.DRIVE_REMOVABLE:
		drive.Kind = "removable"
	case windows.DRIVE_REMOTE:
		drive.Kind = "network"
	case windows.DRIVE_CDROM:
		drive.Kind = "optical"
	}
	if windows.GetDiskFreeSpaceEx(root, &drive.Free, &drive.Total, nil) != nil {
		return Location{}, false
	}
	return drive, true
}

func platformShortcuts() []Location {
	definitions := []struct {
		name, kind string
		id         *windows.KNOWNFOLDERID
	}{
		{"\u7528\u6237\u4e3b\u76ee\u5f55", "profile", windows.FOLDERID_Profile},
		{"\u684c\u9762", "desktop", windows.FOLDERID_Desktop},
		{"\u6587\u6863", "documents", windows.FOLDERID_Documents},
		{"\u4e0b\u8f7d", "downloads", windows.FOLDERID_Downloads},
	}
	result := []Location{}
	for _, definition := range definitions {
		path, err := windows.KnownFolderPath(definition.id, 0)
		if err == nil {
			result = append(result, Location{Name: definition.name, Path: path, Kind: definition.kind})
		}
	}
	return result
}
