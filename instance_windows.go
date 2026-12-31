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
func claimInstance() bool {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		log.Print("single instance: ", err)
		return false
	}
	id := fmt.Sprintf(`Local\%s-%s`, appBundleID, user.User.Sid.String())
	action := showInstance
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--capture":
			action = captureInstance
		case "--quit":
			action = quitInstance
		}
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
	if action == quitInstance {
		e.close()
		return false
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
					if !a.capturing && a.previews.saving == nil && a.recent.savingID == "" {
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
