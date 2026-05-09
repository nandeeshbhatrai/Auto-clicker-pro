//go:build !windows

package clicker

import (
	"errors"
	"time"
)

type WindowsDriver struct{}

func NewWindowsDriver() (*WindowsDriver, error) {
	return nil, errors.New("windows driver is only available on Windows")
}

func (d *WindowsDriver) MouseClickAt(x, y int, button string, doubleClick bool) error {
	return errors.New("windows driver is only available on Windows")
}

func (d *WindowsDriver) KeyPress(spec string) error {
	return errors.New("windows driver is only available on Windows")
}

func (d *WindowsDriver) CursorPosition() (int, int, error) {
	return 0, 0, errors.New("windows driver is only available on Windows")
}

func (d *WindowsDriver) CaptureClick(timeout time.Duration) (int, int, error) {
	return 0, 0, errors.New("windows driver is only available on Windows")
}
