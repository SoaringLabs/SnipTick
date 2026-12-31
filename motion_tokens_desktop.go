//go:build (darwin && !ios) || windows

package main

// Keep the native AppKit transitions and MyGo views in step.
const (
	motionPanelOpenMS       = 320
	motionPanelCloseMS      = 170
	motionPanelK            = 380
	motionPanelDamping      = 22
	motionPanelScale        = 0.93
	motionPanelTravel       = 7
	motionPanelExitScale    = 0.95
	motionPanelExitTravel   = 5
	motionReducedMS         = 120
	motionCopyMS            = 340
	motionCopyK             = 380
	motionCopyDamping       = 19
	motionCopyScale         = 0.68
	motionPressMS           = 100
	motionReleaseMS         = 320
	motionReleaseK          = 420
	motionReleaseDamping    = 20
	motionPressScale        = 0.895
	motionToolbarExitMS     = 195
	motionToolbarExitTravel = 7
	motionToolbarExitScale  = 0.94
	motionToastHoldMS       = 1480
	snipTickAccentLight     = 0x5145CD
	snipTickAccentDark      = 0xA5B4FC
)
