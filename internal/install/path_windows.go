//go:build windows

package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

const (
	hkeyCurrentUser = syscall.Handle(0x80000001)
	keyQueryValue   = 0x0001
	keySetValue     = 0x0002
	envSubkey       = `Environment`
	pathValueName   = `Path`
)

var (
	advapi32               = syscall.NewLazyDLL("advapi32.dll")
	procRegSetValueExW     = advapi32.NewProc("RegSetValueExW")
	user32                 = syscall.NewLazyDLL("user32.dll")
	procSendMessageTimeout = user32.NewProc("SendMessageTimeoutW")
)

func binaryName() string { return "spotgrab.exe" }

func defaultBinDir() (string, error) {
	if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
		return filepath.Join(dir, "Programs", "SpotGrab95"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "AppData", "Local", "Programs", "SpotGrab95"), nil
}

func toolHint(tool string) string {
	switch tool {
	case "yt-dlp":
		return "yt-dlp: winget install --id yt-dlp.yt-dlp -e"
	case "ffmpeg":
		return "ffmpeg: winget install --id Gyan.FFmpeg -e"
	}
	return tool + ": install it and add it to PATH"
}

// readUserPath returns the raw user PATH value and its registry type.
func readUserPath() (string, uint32, error) {
	subkey, err := syscall.UTF16PtrFromString(envSubkey)
	if err != nil {
		return "", 0, err
	}
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(hkeyCurrentUser, subkey, 0, keyQueryValue|keySetValue, &h); err != nil {
		return "", 0, err
	}
	defer syscall.RegCloseKey(h)
	name, err := syscall.UTF16PtrFromString(pathValueName)
	if err != nil {
		return "", 0, err
	}
	var typ, size uint32
	err = syscall.RegQueryValueEx(h, name, nil, &typ, nil, &size)
	if err != nil {
		if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
			return "", syscall.REG_EXPAND_SZ, nil
		}
		return "", 0, err
	}
	if size == 0 {
		return "", typ, nil
	}
	buf := make([]byte, size)
	if err := syscall.RegQueryValueEx(h, name, nil, &typ, &buf[0], &size); err != nil {
		return "", 0, err
	}
	u16 := make([]uint16, 0, size/2)
	for i := 0; i+1 < len(buf); i += 2 {
		u16 = append(u16, uint16(buf[i])|uint16(buf[i+1])<<8)
	}
	return syscall.UTF16ToString(u16), typ, nil
}

// writeUserPath stores the user PATH value in HKCU\Environment.
func writeUserPath(value string, typ uint32) error {
	subkey, err := syscall.UTF16PtrFromString(envSubkey)
	if err != nil {
		return err
	}
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(hkeyCurrentUser, subkey, 0, keySetValue, &h); err != nil {
		return err
	}
	defer syscall.RegCloseKey(h)
	name, err := syscall.UTF16PtrFromString(pathValueName)
	if err != nil {
		return err
	}
	u16, err := syscall.UTF16FromString(value)
	if err != nil {
		return err
	}
	if typ != syscall.REG_EXPAND_SZ && typ != syscall.REG_SZ {
		typ = syscall.REG_EXPAND_SZ
	}
	r1, _, callErr := procRegSetValueExW.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(name)),
		0,
		uintptr(typ),
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)*2),
	)
	if r1 != 0 {
		if callErr != nil && !errors.Is(callErr, syscall.Errno(0)) {
			return fmt.Errorf("RegSetValueEx: %w", callErr)
		}
		return syscall.Errno(r1)
	}
	return nil
}

// broadcastEnvChange tells Explorer and other windows that the environment changed.
func broadcastEnvChange() {
	env, err := syscall.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var result uintptr
	procSendMessageTimeout.Call(
		0xffff, // HWND_BROADCAST
		0x001a, // WM_SETTINGCHANGE
		0,
		uintptr(unsafe.Pointer(env)),
		0x0002, // SMTO_ABORTIFHUNG
		2000,
		uintptr(unsafe.Pointer(&result)),
	)
}

func addToUserPath(dir string) (bool, error) {
	cur, typ, err := readUserPath()
	if err != nil {
		return false, err
	}
	if pathContains(cur, dir, ";") {
		return false, nil
	}
	if err := writeUserPath(appendEnvPath(cur, dir, ";"), typ); err != nil {
		return false, err
	}
	broadcastEnvChange()
	return true, nil
}

func removeFromUserPath(dir string) (bool, error) {
	cur, typ, err := readUserPath()
	if err != nil {
		return false, err
	}
	if !pathContains(cur, dir, ";") {
		return false, nil
	}
	if err := writeUserPath(removeEnvPath(cur, dir, ";"), typ); err != nil {
		return false, err
	}
	broadcastEnvChange()
	return true, nil
}
