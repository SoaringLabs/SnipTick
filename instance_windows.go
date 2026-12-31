package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

const (
	showInstance = iota
	captureInstance
	quitInstance
	stopInstance
)

type instanceEvents [4]windows.Handle

var instance instanceEvents

func (e *instanceEvents) close() {
	for i, h := range e {
		if h != 0 {
			windows.CloseHandle(h)
			e[i] = 0
		}
	}
}

// Native named events work without a Unix socket, broker or network access.
// The Local namespace and user SID keep Terminal Services sessions separate.
// Only these three actions are accepted, never a forwarded command line.
func instanceID() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`Local\%s-%s`, appBundleID, user.User.Sid.String()), nil
}

// Windows can rename a running executable. Wait for the original instance
// to close its event handles before letting setup replace or remove files.
func quitAndWait(id string, timeout time.Duration) error {
	owner := wstr(fmt.Sprintf("%s-%d", id, showInstance))
	quit := wstr(fmt.Sprintf("%s-%d", id, quitInstance))
	sent := false
	deadline := time.Now().Add(timeout)
	for {
		h, err := windows.OpenEvent(windows.SYNCHRONIZE, false, owner)
		if err == windows.ERROR_FILE_NOT_FOUND {
			return nil
		}
		if err != nil {
			return err
		}
		windows.CloseHandle(h)
		if !sent {
			h, err = windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, quit)
			if err == nil {
				err = windows.SetEvent(h)
				windows.CloseHandle(h)
				if err != nil {
					return err
				}
				sent = true
			} else if err != windows.ERROR_FILE_NOT_FOUND {
				return err
			}
		}
		if time.Now().After(deadline) {
			return errUpdateBusy
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func claimInstance() bool {
	id, err := instanceID()
	if err != nil {
		log.Print("single instance: ", err)
		return false
	}
	action := showInstance
	if len(os.Args) > 1 && os.Args[1] == "--capture" {
		action = captureInstance
	}
	var e instanceEvents
	for i := range e {
		name := wstr(fmt.Sprintf("%s-%d", id, i))
		if i == stopInstance {
			name = nil
		}
		h, err := windows.CreateEvent(nil, 0, 0, name)
		if h == 0 {
			log.Print("single instance: ", err)
			e.close()
			return false
		}
		e[i] = h
		if i == 0 && err == windows.ERROR_ALREADY_EXISTS {
			defer e.close()
			if action == showInstance {
				_ = windows.SetEvent(h)
				return false
			}
			// A launch can race the first process creating its other two events.
			for attempt := 0; attempt < 50; attempt++ {
				target, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, wstr(fmt.Sprintf("%s-%d", id, action)))
				if err == nil {
					_ = windows.SetEvent(target)
					windows.CloseHandle(target)
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			return false
		}
	}
	instance = e
	return true
}
func listenForLaunches(a *snipTick) {
	e := instance
	if e[stopInstance] == 0 {
		return
	}
	done := make(chan struct{})
	// This waiter sleeps in the kernel, without a polling timer or socket.
	go func() {
		defer close(done)
		for {
			event, err := windows.WaitForMultipleObjects(e[:], false, windows.INFINITE)
			if err != nil || event >= stopInstance {
				return
			}
			a.settings.Update(func() {
				if a.quitting {
					return
				}
				switch event {
				case quitInstance:
					if !a.updateBlocked() {
						mygo.App.Quit()
					}
				case captureInstance:
					a.beginCapture(false, selectionAutomatic)
				case showInstance:
					if !a.capturing {
						a.showSettings()
					}
				}
			})
		}
	}()
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		_ = windows.SetEvent(e[stopInstance])
		<-done
		e.close()
	})
}
