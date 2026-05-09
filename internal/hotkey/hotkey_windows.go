//go:build windows

package hotkey

import (
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	user32                 = syscall.NewLazyDLL("user32.dll")
	procRegisterHotKey     = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey   = user32.NewProc("UnregisterHotKey")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procPostThreadMessageW = user32.NewProc("PostThreadMessageW")
	procGetCurrentThreadID = kernel32.NewProc("GetCurrentThreadId")
)

const (
	wmHotKey = 0x0312
	wmQuit   = 0x0012
	modAlt   = 0x0001
	modControl = 0x0002
	modShift = 0x0004
	modWin   = 0x0008
)

type Service struct {
	threadID uint32
	events   chan int
	done     chan struct{}
	once     sync.Once
}

type message struct {
	hwnd   uintptr
	message uint32
	wParam uintptr
	lParam uintptr
	time   uint32
	ptX    int32
	ptY    int32
}

func Start(definitions []Definition) (*Service, <-chan int, error) {
	service := &Service{
		events: make(chan int),
		done:   make(chan struct{}),
	}
	ready := make(chan error, 1)
	go service.loop(definitions, ready)
	if err := <-ready; err != nil {
		return nil, nil, err
	}
	return service, service.events, nil
}

func (s *Service) loop(definitions []Definition, ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	threadID, _, _ := procGetCurrentThreadID.Call()
	s.threadID = uint32(threadID)

	for _, definition := range definitions {
		parsed, err := Parse(definition.Spec)
		if err != nil {
			ready <- fmt.Errorf("%s: %w", definition.Name, err)
			close(s.events)
			return
		}
		if ok, _, _ := procRegisterHotKey.Call(0, uintptr(definition.ID), uintptr(parsed.Modifiers), uintptr(parsed.VK)); ok == 0 {
			ready <- fmt.Errorf("failed to register hotkey %s (%s)", definition.Name, definition.Spec)
			close(s.events)
			return
		}
	}

	ready <- nil
	defer s.unregister(definitions)
	defer close(s.events)

	for {
		var msg message
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if msg.message == wmHotKey {
			s.events <- int(msg.wParam)
		}
		select {
		case <-s.done:
			return
		default:
		}
	}
}

func (s *Service) unregister(definitions []Definition) {
	for _, definition := range definitions {
		procUnregisterHotKey.Call(0, uintptr(definition.ID))
	}
}

func (s *Service) Stop() {
	s.once.Do(func() {
		close(s.done)
		if s.threadID != 0 {
			procPostThreadMessageW.Call(uintptr(s.threadID), uintptr(wmQuit), 0, 0)
		}
	})
}
