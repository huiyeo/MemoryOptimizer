package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	procRegOpenKeyExW    = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW = modAdvapi32.NewProc("RegQueryValueExW")
	procRegSetValueExW   = modAdvapi32.NewProc("RegSetValueExW")
	procRegDeleteValueW  = modAdvapi32.NewProc("RegDeleteValueW")
	procRegCloseKey      = modAdvapi32.NewProc("RegCloseKey")
)

const (
	autoStartTaskName = "MemoryOptimizerAutoStart"
	runRegSubKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
	runRegValueName   = "MemoryOptimizer"

	hkeyCurrentUser   = uintptr(0x80000001)
	keyRead           = 0x20019
	keySetValue       = 0x0002
	regSZ             = 1
	errorFileNotFound = 2
	createNoWindow    = 0x08000000
)

func runHiddenCommand(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	return cmd.Run()
}

func encodeUTF16LEWithBOM(s string) []byte {
	units := utf16.Encode([]rune(s))
	buf := make([]byte, 2+len(units)*2)
	buf[0] = 0xFF
	buf[1] = 0xFE
	for i, u := range units {
		buf[2+i*2] = byte(u)
		buf[2+i*2+1] = byte(u >> 8)
	}
	return buf
}

func hasRunRegistryEntry() bool {
	subKey, _ := syscall.UTF16PtrFromString(runRegSubKey)
	var hKey uintptr
	rc, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subKey)), 0, keyRead, uintptr(unsafe.Pointer(&hKey)))
	if rc != 0 {
		return false
	}
	defer procRegCloseKey.Call(hKey)

	valName, _ := syscall.UTF16PtrFromString(runRegValueName)
	rc, _, _ = procRegQueryValueExW.Call(hKey, uintptr(unsafe.Pointer(valName)), 0, 0, 0, 0)
	return rc == 0
}

func setRunRegistryEntry(cmdLine string) error {
	subKey, _ := syscall.UTF16PtrFromString(runRegSubKey)
	var hKey uintptr
	rc, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subKey)), 0, keySetValue, uintptr(unsafe.Pointer(&hKey)))
	if rc != 0 {
		return fmt.Errorf("RegOpenKeyExW failed: %d", rc)
	}
	defer procRegCloseKey.Call(hKey)

	valName, _ := syscall.UTF16PtrFromString(runRegValueName)
	data, err := syscall.UTF16FromString(cmdLine)
	if err != nil {
		return err
	}
	byteLen := uint32(len(data) * 2)
	rc, _, _ = procRegSetValueExW.Call(
		hKey,
		uintptr(unsafe.Pointer(valName)),
		0,
		regSZ,
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(byteLen),
	)
	if rc != 0 {
		return fmt.Errorf("RegSetValueExW failed: %d", rc)
	}
	return nil
}

func deleteRunRegistryEntry() error {
	subKey, _ := syscall.UTF16PtrFromString(runRegSubKey)
	var hKey uintptr
	rc, _, _ := procRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(subKey)), 0, keySetValue, uintptr(unsafe.Pointer(&hKey)))
	if rc != 0 {
		if rc == errorFileNotFound {
			return nil
		}
		return fmt.Errorf("RegOpenKeyExW failed: %d", rc)
	}
	defer procRegCloseKey.Call(hKey)

	valName, _ := syscall.UTF16PtrFromString(runRegValueName)
	rc, _, _ = procRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(valName)))
	if rc != 0 && rc != errorFileNotFound {
		return fmt.Errorf("RegDeleteValueW failed: %d", rc)
	}
	return nil
}

func hasScheduledAutoStartTask() bool {
	return runHiddenCommand("schtasks", "/Query", "/TN", autoStartTaskName) == nil
}

// IsAutoStartEnabled reports whether either the elevated Scheduled Task or HKCU Run entry is active.
func IsAutoStartEnabled() bool {
	return hasRunRegistryEntry() || hasScheduledAutoStartTask()
}

// SetAutoStart registers or removes logon auto-start cleanly without UAC or console popups.
func SetAutoStart(enabled bool, elevated bool, exePath string) error {
	if !enabled {
		regErr := deleteRunRegistryEntry()
		if hasScheduledAutoStartTask() {
			if err := runHiddenCommand("schtasks", "/Delete", "/TN", autoStartTaskName, "/F"); err != nil {
				return fmt.Errorf("删除高权限计划任务失败（若此前在深度模式下开启，请先以管理员权限重启后再取消）: %w", err)
			}
		}
		return regErr
	}

	if elevated {
		xmlStr, err := buildAutoStartTaskXML(exePath)
		if err != nil {
			return err
		}
		tmpFile, err := os.CreateTemp("", "memopt-task-*.xml")
		if err != nil {
			return err
		}
		tmpPath := tmpFile.Name()
		defer os.Remove(tmpPath)
		if _, err := tmpFile.Write(encodeUTF16LEWithBOM(xmlStr)); err != nil {
			tmpFile.Close()
			return err
		}
		if err := tmpFile.Close(); err != nil {
			return err
		}
		if err := runHiddenCommand("schtasks", "/Create", "/TN", autoStartTaskName, "/XML", tmpPath, "/F"); err != nil {
			return err
		}
		_ = deleteRunRegistryEntry()
		return nil
	}

	if hasScheduledAutoStartTask() {
		if err := runHiddenCommand("schtasks", "/Delete", "/TN", autoStartTaskName, "/F"); err != nil {
			return fmt.Errorf("替换高权限计划任务失败（请先以管理员权限重启后再修改）: %w", err)
		}
	}
	return setRunRegistryEntry(fmt.Sprintf(`"%s" --no-elevate`, exePath))
}
