package clicker

import (
	"errors"
	"sync"
	"time"

	"autoclicker/internal/config"
)

type Driver interface {
	MouseClickAt(x, y int, button string, doubleClick bool) error
	KeyPress(spec string) error
	CursorPosition() (int, int, error)
	CaptureClick(timeout time.Duration) (int, int, error)
}

type Runner struct {
	driver  Driver
	mu      sync.Mutex
	running bool
	stop    chan struct{}
	done    chan struct{}
}

func New(driver Driver) *Runner {
	return &Runner{driver: driver}
}

func (r *Runner) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

func (r *Runner) Start(settings config.Settings) error {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return errors.New("runner is already running")
	}
	if len(settings.Actions) == 0 {
		r.mu.Unlock()
		return errors.New("no actions configured")
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	r.running = true
	r.stop = stop
	r.done = done
	r.mu.Unlock()

	go r.loop(stop, done, settings)
	return nil
}

func (r *Runner) Stop() {
	r.mu.Lock()
	if !r.running {
		r.mu.Unlock()
		return
	}
	stop := r.stop
	done := r.done
	r.running = false
	r.stop = nil
	r.done = nil
	r.mu.Unlock()

	close(stop)
	<-done
}

func (r *Runner) loop(stop <-chan struct{}, done chan<- struct{}, settings config.Settings) {
	defer close(done)
	defer func() {
		r.mu.Lock()
		r.running = false
		r.stop = nil
		r.done = nil
		r.mu.Unlock()
	}()

	for {
		for _, action := range settings.Actions {
			select {
			case <-stop:
				return
			default:
			}

			if err := r.execute(action); err != nil {
				return
			}
			if action.DelayMS > 0 {
				timer := time.NewTimer(time.Duration(action.DelayMS) * time.Millisecond)
				select {
				case <-stop:
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		}

		if !settings.SequenceLoop {
			return
		}
		if settings.LoopDelayMS > 0 {
			timer := time.NewTimer(time.Duration(settings.LoopDelayMS) * time.Millisecond)
			select {
			case <-stop:
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

func (r *Runner) execute(action config.Action) error {
	switch action.Type {
	case config.ActionMouse:
		return r.driver.MouseClickAt(action.X, action.Y, action.Button, action.DoubleClick)
	case config.ActionKey:
		return r.driver.KeyPress(action.Key)
	default:
		return errors.New("unsupported action type")
	}
}
