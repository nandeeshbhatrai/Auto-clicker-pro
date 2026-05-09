//go:build !windows

package hotkey

import "errors"

const (
	modAlt     = 0x0001
	modControl = 0x0002
	modShift   = 0x0004
	modWin     = 0x0008
)

type Service struct{}

func Start(definitions []Definition) (*Service, <-chan int, error) {
	return nil, nil, errors.New("hotkeys are only available on Windows")
}

func (s *Service) Stop() {}
