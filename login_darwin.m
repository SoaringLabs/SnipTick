#import <AppKit/AppKit.h>
#import <ServiceManagement/ServiceManagement.h>
#import <os/log.h>
#include "login.h"

static BOOL IsInstalledInApplications(void) {
    NSString *bundlePath = NSBundle.mainBundle.bundleURL.URLByResolvingSymlinksInPath.path;
    NSArray<NSURL *> *directories = [NSFileManager.defaultManager URLsForDirectory:NSApplicationDirectory
                                                                         inDomains:NSLocalDomainMask | NSUserDomainMask];
    for (NSURL *directory in directories) {
        NSString *path = directory.URLByResolvingSymlinksInPath.path;
        if ([bundlePath hasPrefix:[path stringByAppendingString:@"/"]]) return YES;
    }
    return NO;
}

int SNPLoginItemStatus(void) {
    if (!IsInstalledInApplications()) return SNPLoginNotInstalled;
    switch (SMAppService.mainAppService.status) {
        case SMAppServiceStatusNotRegistered: return SNPLoginNotRegistered;
        case SMAppServiceStatusEnabled: return SNPLoginEnabled;
        case SMAppServiceStatusRequiresApproval: return SNPLoginRequiresApproval;
        case SMAppServiceStatusNotFound: return SNPLoginUnavailable;
    }
    return SNPLoginUnavailable;
}

int SNPSetLoginItemEnabled(int enabled) {
    int status = SNPLoginItemStatus();
    if (status == SNPLoginNotInstalled) return 0;

    BOOL registered = status == SNPLoginEnabled || status == SNPLoginRequiresApproval;
    if (enabled ? registered : status == SNPLoginNotRegistered) return 1;

    SMAppService *service = SMAppService.mainAppService;
    NSError *error = nil;
    BOOL success = enabled ? [service registerAndReturnError:&error] : [service unregisterAndReturnError:&error];
    if (!success) {
        int current = SNPLoginItemStatus();
        if (enabled && (current == SNPLoginEnabled || current == SNPLoginRequiresApproval)) return 1;
        if (!enabled && current == SNPLoginNotRegistered) return 1;
        os_log_error(OS_LOG_DEFAULT, "SnipTick login item: %{public}@", error);
    }
    return success;
}

int SNPInitializeLoginItem(void) {
    int status = SNPLoginItemStatus();
    if (status == SNPLoginNotInstalled) return 1;

    // Remember the initial default independently of the system's current state so
    // a later opt-out in Login Items survives subsequent launches.
    NSUserDefaults *defaults = NSUserDefaults.standardUserDefaults;
    NSString *key = @"SnipTickLoginItemInitialized";
    if ([defaults boolForKey:key]) return 1;
    [defaults setBool:YES forKey:key];
    return SNPSetLoginItemEnabled(1);
}

void SNPOpenLoginItemSettings(void) {
    [SMAppService openSystemSettingsLoginItems];
}
