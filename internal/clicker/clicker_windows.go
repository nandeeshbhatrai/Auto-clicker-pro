//go:build windows

package clicker

import (
	"errors"
	"syscall"
	"time"
	"unsafe"

	"autoclicker/internal/hotkey"
)

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	procMouseEvent   = user32.NewProc("mouse_event")
	procSetCursorPos = user32.NewProc("SetCursorPos")
	procGetCursorPos = user32.NewProc("GetCursorPos")
	procKeybdEvent   = user32.NewProc("keybd_event")
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
)

const (
	mouseLeftDown   = 0x0002
	mouseLeftUp     = 0x0004
	mouseRightDown  = 0x0008
	mouseRightUp    = 0x0010
	mouseMiddleDown = 0x0020
	mouseMiddleUp   = 0x0040
	keyEventKeyUp   = 0x0002
)

type WindowsDriver struct{}

func NewWindowsDriver() (*WindowsDriver, error) {
	return &WindowsDriver{}, nil
}

func (d *WindowsDriver) CursorPosition() (int, int, error) {
	var point struct {
		x int32
		y int32
	}
	if r, _, err := procGetCursorPos.Call(uintptr(unsafe.Pointer(&point))); r == 0 {
		return 0, 0, err
	}
	return int(point.x), int(point.y), nil
}

func (d *WindowsDriver) MouseClickAt(x, y int, button string, doubleClick bool) error {
	if r, _, err := procSetCursorPos.Call(uintptr(int32(x)), uintptr(int32(y))); r == 0 {
		return err
	}
	if err := clickOnce(button); err != nil {
		return err
	}
	if doubleClick {
		time.Sleep(45 * time.Millisecond)
		if err := clickOnce(button); err != nil {
			return err
		}
	}
	return nil
}

func (d *WindowsDriver) KeyPress(spec string) error {
	parsed, err := hotkey.Parse(spec)
	if err != nil {
		return err
	}
	if err := keyDownUp(parsed.Modifiers, parsed.VK); err != nil {
		return err
	}
	return nil
}

func (d *WindowsDriver) CaptureClick(timeout time.Duration) (int, int, error) {
	const vkLButton = 0x01
	// wait until button is released
	start := time.Now()
	for {
		if time.Since(start) > timeout {
			return 0, 0, errors.New("capture timeout")
		}
		r, _, _ := procGetAsyncKeyState.Call(uintptr(vkLButton))
		if r&0x8000 == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// wait for press
	for {
		if time.Since(start) > timeout {
			return 0, 0, errors.New("capture timeout")
		}
		r, _, _ := procGetAsyncKeyState.Call(uintptr(vkLButton))
		if r&0x8000 != 0 {
			var point struct{ x, y int32 }
			if rr, _, err := procGetCursorPos.Call(uintptr(unsafe.Pointer(&point))); rr == 0 {
				return 0, 0, err
			}
			return int(point.x), int(point.y), nil
		}
		time.Sleep(8 * time.Millisecond)
	}
}

func clickOnce(button string) error {
	var downFlag, upFlag uint32
	switch button {
	case "left":
		downFlag, upFlag = mouseLeftDown, mouseLeftUp
	case "right":
		downFlag, upFlag = mouseRightDown, mouseRightUp
	case "middle":
		downFlag, upFlag = mouseMiddleDown, mouseMiddleUp
	default:
		return errors.New("unsupported mouse button")
	}
	if _, _, err := procMouseEvent.Call(uintptr(downFlag), 0, 0, 0, 0); err != syscall.Errno(0) {
		return err
	}
	if _, _, err := procMouseEvent.Call(uintptr(upFlag), 0, 0, 0, 0); err != syscall.Errno(0) {
		return err
	}
	return nil
}

func keyDownUp(modifiers uint32, vk uint32) error {
	apply := func(key uint32, flags uint32) error {
		if _, _, err := procKeybdEvent.Call(uintptr(key), 0, uintptr(flags), 0); err != syscall.Errno(0) {
			return err
		}
		return nil
	}

	if modifiers&0x0002 != 0 {
		if err := apply(0x11, 0); err != nil {
			return err
		}
	}
	if modifiers&0x0001 != 0 {
		if err := apply(0x12, 0); err != nil {
			return err
		}
	}
	if modifiers&0x0004 != 0 {
		if err := apply(0x10, 0); err != nil {
			return err
		}
	}
	if modifiers&0x0008 != 0 {
		if err := apply(0x5B, 0); err != nil {
			return err
		}
	}

	if err := apply(vk, 0); err != nil {
		return err
	}
	if err := apply(vk, keyEventKeyUp); err != nil {
		return err
	}

	if modifiers&0x0008 != 0 {
		if err := apply(0x5B, keyEventKeyUp); err != nil {
			return err
		}
	}
	if modifiers&0x0004 != 0 {
		if err := apply(0x10, keyEventKeyUp); err != nil {
			return err
		}
	}
	if modifiers&0x0001 != 0 {
		if err := apply(0x12, keyEventKeyUp); err != nil {
			return err
		}
	}
	if modifiers&0x0002 != 0 {
		if err := apply(0x11, keyEventKeyUp); err != nil {
			return err
		}
	}
	return nil
}
