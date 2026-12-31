package main

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestQuitAndWaitRequiresInstanceExit(t *testing.T) {
	id := fmt.Sprintf("Local\\SnipTick-Test-Quit-%d", os.Getpid())
	if err := quitAndWait(id, time.Second); err != nil {
		t.Fatal(err)
	}
	var events instanceEvents
	defer events.close()
	for _, i := range []int{showInstance, quitInstance} {
		h, err := windows.CreateEvent(nil, 0, 0, wstr(fmt.Sprintf("%s-%d", id, i)))
		if err != nil {
			t.Fatal(err)
		}
		events[i] = h
	}
	if err := quitAndWait(id, 50*time.Millisecond); !errors.Is(err, errUpdateBusy) {
		t.Fatalf("expected busy, got %v", err)
	}
	if status, err := windows.WaitForSingleObject(events[quitInstance], 0); err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatal("missing quit request", status, err)
	}
	done := make(chan error, 1)
	go func() { done <- quitAndWait(id, 2*time.Second) }()
	if status, err := windows.WaitForSingleObject(events[quitInstance], 1000); err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatal("missing retry", status, err)
	}
	windows.CloseHandle(events[showInstance])
	events[showInstance] = 0
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
