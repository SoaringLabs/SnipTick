//go:build (darwin && !ios) || windows

package main

import (
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	screenshotActionDirectoryPrefix = "action-"
	screenshotActionRetention       = 24 * time.Hour
	screenshotActionFeedback        = 3 * time.Second
)

type screenshotSystemAction struct {
	item  *previewItem
	share bool
	path  string
}

func (s *previewStack) canUseScreenshot(a *snipTick, item *previewItem) bool {
	return !a.quitting && !a.capturing && s.viewing == nil && a.recent.viewingID == "" && s.saving == nil &&
		s.exporting == nil && s.systemAction == nil && item.leaveAt.IsZero() && len(item.png) > 0
}

func (a *snipTick) previewMoreButton(c *ui.Context, item *previewItem, p previewPalette) {
	s := &a.previews
	label := localized("More Screenshot Actions")
	button := previewActionButton(c, 30).Label(label).Tooltip(label).Disabled(!s.canUseScreenshot(a, item))
	button.Menu(func(menu *ui.Menu) {
		if pin := a.pinFor(item); pin != nil {
			if menu.Item(localized("Open Large Screenshot Preview")).Chosen() {
				s.openLargePreview(a, item, time.Now())
			}
			if menu.Item(localized("Reset Pin Size")).Chosen() {
				resetPin(pin.handle())
			}
		}
		if menu.Item(localized("Copy Text")).Disabled(s.reading != nil).Chosen() {
			s.copyScreenshotText(a, item)
		}
		if menu.Item(localized("Translate Text…")).Chosen() {
			a.translateScreenshotItem(item)
		}
		if menu.Item(localized("Open in Preview")).Chosen() {
			s.runScreenshotSystemAction(a, item, false, ui.Rect{})
		}
		if menu.Item(localized("Share…")).Chosen() {
			s.runScreenshotSystemAction(a, item, true, button.Bounds())
		}
	})
	if button.Hovered() || button.Pressed() {
		button.Background(p.closeHover)
	}
	button.Draw(func(painter *ui.Painter, bounds ui.Rect) {
		x, y := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
		for i := -1; i <= 1; i++ {
			var dot ui.Path
			dot.Circle(x+float32(i)*4, y, 1)
			painter.FillPath(&dot, p.btnText)
		}
	})
}

func (s *previewStack) copyScreenshotText(a *snipTick, item *previewItem) {
	if !s.canUseScreenshot(a, item) || s.reading != nil {
		return
	}

	changeCount := clipboardChangeCount()
	s.reading = item
	item.actionFeedback = localized("Recognizing Text…")
	item.actionFeedbackUntil = time.Time{}
	item.actionFailed = false
	s.refreshScreenshotAction(a, item)
	go func() {
		result, ok := item.ocr.read(func() (string, bool) { return recognizeScreenshotText(item.png) })
		mygo.RunOnMain(func() {
			s.reading = nil
			if a.quitting || !item.leaveAt.IsZero() {
				return
			}

			label, failed := "No Text Found", false
			switch {
			case !ok:
				label, failed = "Couldn’t Recognize Text", true
			case result != "":
				status := clipboardResult(clipboardSkipped)
				if !a.capturing {
					status = writeRecognizedText(result, changeCount)
				}
				switch status {
				case clipboardCopied:
					label = "Text Copied"
				case clipboardSkipped:
					label = "Text Not Copied"
				default:
					label, failed = "Clipboard Write Failed", true
				}
			}
			s.showScreenshotActionFeedback(a, item, label, failed)
		})
	}()
}

func (s *previewStack) runScreenshotSystemAction(a *snipTick, item *previewItem, share bool, anchor ui.Rect) {
	if !s.canUseScreenshot(a, item) {
		return
	}
	action := &screenshotSystemAction{item: item, share: share}
	s.systemAction = action
	s.refreshScreenshotAction(a, item)

	go func() {
		root, err := screenshotActionCacheDirectory()
		var path string
		if err == nil {
			path, err = writeTemporaryScreenshot(root, screenshotActionDirectoryPrefix, item)
		}
		if err != nil {
			log.Printf("prepare screenshot for system action: %v", err)
		}
		mygo.RunOnMain(func() {
			action.path = path
			if a.quitting || !item.leaveAt.IsZero() {
				s.finishScreenshotSystemAction(a, false, false)
				return
			}
			if err != nil {
				s.finishScreenshotSystemAction(a, false, true)
				return
			}

			openScreenshotAction(nativeHandle(a.screenshotWindow(item).NativeHandle()), path, share, anchor)
		})
	}()
}

func (s *previewStack) finishScreenshotSystemAction(a *snipTick, keepFile, failed bool) {
	action := s.systemAction
	if action == nil {
		return
	}
	s.systemAction = nil
	if action.path != "" {
		directory := filepath.Dir(action.path)
		if keepFile {
			// The destination can need the PNG after the picker closes.
			time.AfterFunc(screenshotActionRetention, func() { removeTemporaryScreenshot(directory) })
		} else {
			go removeTemporaryScreenshot(directory)
		}
	}
	if a.quitting {
		return
	}
	if failed {
		label := "Couldn’t Open in Preview"
		if action.share {
			label = "Couldn’t Open Share Menu"
		}
		s.showScreenshotActionFeedback(a, action.item, label, true)
		return
	}
	s.refreshScreenshotAction(a, action.item)
}

func (s *previewStack) showScreenshotActionFeedback(a *snipTick, item *previewItem, label string, failed bool) {
	item.actionFeedback = localized(label)
	item.actionFeedbackUntil = time.Now().Add(screenshotActionFeedback)
	item.actionFailed = failed
	s.refreshScreenshotAction(a, item)
}

func (s *previewStack) refreshScreenshotAction(a *snipTick, item *previewItem) {
	now := time.Now()
	s.updateCountdown(item, now, item.dragging)
	s.schedule(a, now)
	a.invalidateScreenshotWindows()
}

func screenshotActionCacheDirectory() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, appBundleID, "ScreenshotActions"), nil
}

func pruneScreenshotActionCache() {
	if root, err := screenshotActionCacheDirectory(); err == nil {
		pruneTemporaryScreenshots(root, screenshotActionDirectoryPrefix, screenshotActionRetention)
	}
}
