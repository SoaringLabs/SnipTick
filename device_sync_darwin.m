#import <AppKit/AppKit.h>
#import <Network/Network.h>
#import <SystemConfiguration/SystemConfiguration.h>
#include <arpa/inet.h>
#include <dns_sd.h>
#include <net/if.h>
#include <stdlib.h>
#include <string.h>
#include <sys/sysctl.h>
#include "device_sync_native.h"
#include "_cgo_export.h"

#ifndef kDNSServiceErr_PolicyDenied
#define kDNSServiceErr_PolicyDenied (-65570)
#endif

static char *SNPCopyUTF8CString(NSString *str) {
    if (!str) return NULL;
    const char *utf8 = str.UTF8String;
    if (!utf8) return NULL;
    return strdup(utf8);
}

char *SNPCopyLocalComputerName(void) {
    @autoreleasepool {
        CFStringRef name = SCDynamicStoreCopyComputerName(NULL, NULL);
        if (name) {
            NSString *ns = CFBridgingRelease(name);
            if (ns.length > 0) {
                return SNPCopyUTF8CString(ns);
            }
        }
        NSString *hostName = NSProcessInfo.processInfo.hostName;
        if (hostName.length > 0) {
            if ([hostName hasSuffix:@".local"]) {
                hostName = [hostName substringToIndex:hostName.length - 6];
            }
            return SNPCopyUTF8CString(hostName);
        }
        return strdup("Mac");
    }
}

char *SNPCopyLocalDeviceIcon(void) {
    char model[128] = {0};
    size_t len = sizeof(model) - 1;
    if (sysctlbyname("hw.model", model, &len, NULL, 0) != 0) {
        return strdup("laptop");
    }
    NSString *m = [NSString stringWithUTF8String:model];
    if ([m hasPrefix:@"MacBook"]) return strdup("laptop");
    if ([m hasPrefix:@"iMac"] ||
        [m isEqualToString:@"Mac15,4"] || [m isEqualToString:@"Mac15,5"] ||
        [m isEqualToString:@"Mac16,2"] || [m isEqualToString:@"Mac16,3"]) {
        return strdup("imac");
    }
    if ([m hasPrefix:@"MacStudio"] ||
        [m isEqualToString:@"Mac13,1"] || [m isEqualToString:@"Mac13,2"] ||
        [m isEqualToString:@"Mac14,13"] || [m isEqualToString:@"Mac14,14"] ||
        [m isEqualToString:@"Mac15,14"] || [m isEqualToString:@"Mac16,9"]) {
        return strdup("studio");
    }
    if ([m hasPrefix:@"Macmini"] ||
        [m isEqualToString:@"Mac14,3"] || [m isEqualToString:@"Mac14,12"] ||
        [m isEqualToString:@"Mac16,10"] || [m isEqualToString:@"Mac16,11"]) {
        return strdup("mini");
    }
    return strdup("laptop");
}

void SNPOpenLocalNetworkSettings(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        NSURL *url = [NSURL URLWithString:@"x-apple.systempreferences:com.apple.preference.security?Privacy_LocalNetwork"];
        [NSWorkspace.sharedWorkspace openURL:url];
    });
}

static void SNPRunSyncOnMain(dispatch_block_t block) {
    if ([NSThread isMainThread]) {
        block();
    } else {
        dispatch_sync(dispatch_get_main_queue(), block);
    }
}

long SNPSilentClipboardChangeCount(void) {
    __block long count = 0;
    SNPRunSyncOnMain(^{
        count = (long)NSPasteboard.generalPasteboard.changeCount;
    });
    return count;
}

bool SNPSilentClipboardWritePNG(const void *bytes, size_t size, long expectedChangeCount) {
    if (!bytes || size == 0) return false;
    NSData *png = [NSData dataWithBytes:bytes length:size];
    if (!png) return false;
    __block BOOL written = NO;
    SNPRunSyncOnMain(^{
        NSPasteboard *board = NSPasteboard.generalPasteboard;
        if ((long)board.changeCount != expectedChangeCount) {
            return;
        }
        NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
        if (![item setData:png forType:NSPasteboardTypePNG]) {
            return;
        }
        // Keep received LAN-synced items local to this Mac so Apple Universal
        // Clipboard does not bounce them back across iCloud devices.
        [board prepareForNewContentsWithOptions:NSPasteboardContentsCurrentHostOnly];
        written = [board writeObjects:@[item]];
    });
    return written ? true : false;
}

bool SNPSilentClipboardWriteText(const char *text, size_t size, long expectedChangeCount) {
    if (!text || size == 0) return false;
    NSString *str = [[NSString alloc] initWithBytes:text length:size encoding:NSUTF8StringEncoding];
    if (!str || str.length == 0) return false;
    __block BOOL written = NO;
    SNPRunSyncOnMain(^{
        NSPasteboard *board = NSPasteboard.generalPasteboard;
        if ((long)board.changeCount != expectedChangeCount) {
            return;
        }
        NSPasteboardItem *item = [[NSPasteboardItem alloc] init];
        if (![item setString:str forType:NSPasteboardTypeString]) {
            return;
        }
        [board prepareForNewContentsWithOptions:NSPasteboardContentsCurrentHostOnly];
        written = [board writeObjects:@[item]];
    });
    return written ? true : false;
}

#pragma mark - Bonjour (DNS-SD) Discovery & Advertisement

@interface SNPBonjourEntry : NSObject
@property(nonatomic, copy) NSString *key;
@property(nonatomic, copy) NSString *serviceName;
@property(nonatomic, copy) NSString *regtype;
@property(nonatomic, copy) NSString *domain;
@property(nonatomic) uint32_t interfaceIndex;
@property(nonatomic, copy) NSString *peerID;
@property(nonatomic, copy) NSString *peerName;
@property(nonatomic, copy) NSString *peerIcon;
@property(nonatomic, copy) NSString *hostTarget;
@property(nonatomic) uint16_t port;
@property(nonatomic, strong) NSMutableArray<NSString *> *ipv4Addrs;
@property(nonatomic, strong) NSMutableArray<NSString *> *ipv6Addrs;
@property(nonatomic) DNSServiceRef resolveRef;
@property(nonatomic) DNSServiceRef addrRef;
@property(nonatomic) uint64_t generation;
@end

@implementation SNPBonjourEntry
- (instancetype)init {
    self = [super init];
    if (self) {
        _ipv4Addrs = [NSMutableArray array];
        _ipv6Addrs = [NSMutableArray array];
    }
    return self;
}

- (void)cancelQueries {
    if (_resolveRef) {
        DNSServiceRefDeallocate(_resolveRef);
        _resolveRef = NULL;
    }
    if (_addrRef) {
        DNSServiceRefDeallocate(_addrRef);
        _addrRef = NULL;
    }
}

- (void)dealloc {
    [self cancelQueries];
}
@end

static dispatch_queue_t snpBonjourQueue(void) {
    static dispatch_queue_t q = nil;
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        q = dispatch_queue_create("dev.sniptick.lan-sync.bonjour", DISPATCH_QUEUE_SERIAL);
    });
    return q;
}

static DNSServiceRef snpRegisterRef = NULL;
static DNSServiceRef snpBrowseRef = NULL;
static uint64_t snpBonjourGeneration = 0;
static NSMutableDictionary<NSString *, SNPBonjourEntry *> *snpBonjourEntries = nil;

static NSString *SNPExtractTXTString(uint16_t txtLen, const unsigned char *txtRecord, const char *key) {
    uint8_t valueLen = 0;
    const void *val = TXTRecordGetValuePtr(txtLen, txtRecord, key, &valueLen);
    if (!val || valueLen == 0) return nil;
    return [[NSString alloc] initWithBytes:val length:valueLen encoding:NSUTF8StringEncoding];
}

static void SNPEmitBonjourPeerUpdate(SNPBonjourEntry *entry) {
    if (entry.peerID.length == 0 || entry.port == 0) return;
    NSMutableArray<NSString *> *all = [NSMutableArray array];
    [all addObjectsFromArray:entry.ipv4Addrs];
    [all addObjectsFromArray:entry.ipv6Addrs];
    if (all.count == 0) return;
    NSString *csv = [all componentsJoinedByString:@","];
    NSString *name = entry.peerName.length > 0 ? entry.peerName : entry.serviceName;
    NSString *icon = entry.peerIcon.length > 0 ? entry.peerIcon : @"laptop";
    SNPDeviceSyncPeerUp(
        (char *)entry.peerID.UTF8String,
        (char *)(name ? name.UTF8String : "Mac"),
        (char *)icon.UTF8String,
        (char *)csv.UTF8String,
        (int)entry.port
    );
}

static void SNPAddrInfoCallback(DNSServiceRef sdRef,
                                DNSServiceFlags flags,
                                uint32_t interfaceIndex,
                                DNSServiceErrorType errorCode,
                                const char *hostname,
                                const struct sockaddr *address,
                                uint32_t ttl,
                                void *context) {
    (void)sdRef;
    (void)hostname;
    (void)ttl;
    SNPBonjourEntry *entry = (__bridge SNPBonjourEntry *)context;
    if (!entry || entry.generation != snpBonjourGeneration) return;
    if (errorCode != kDNSServiceErr_NoError || !address) {
        if (errorCode == kDNSServiceErr_PolicyDenied) {
            SNPDeviceSyncDiscoveryError((int)errorCode);
        }
        return;
    }

    char ipBuf[INET6_ADDRSTRLEN] = {0};
    if (address->sa_family == AF_INET) {
        const struct sockaddr_in *sin = (const struct sockaddr_in *)address;
        if (inet_ntop(AF_INET, &sin->sin_addr, ipBuf, sizeof(ipBuf))) {
            NSString *ip = [NSString stringWithUTF8String:ipBuf];
            if (flags & kDNSServiceFlagsAdd) {
                if (![entry.ipv4Addrs containsObject:ip]) {
                    [entry.ipv4Addrs addObject:ip];
                }
            } else {
                [entry.ipv4Addrs removeObject:ip];
            }
        }
    } else if (address->sa_family == AF_INET6) {
        const struct sockaddr_in6 *sin6 = (const struct sockaddr_in6 *)address;
        if (inet_ntop(AF_INET6, &sin6->sin6_addr, ipBuf, sizeof(ipBuf))) {
            NSString *ip = [NSString stringWithUTF8String:ipBuf];
            if (IN6_IS_ADDR_LINKLOCAL(&sin6->sin6_addr)) {
                char ifName[IF_NAMESIZE] = {0};
                uint32_t idx = interfaceIndex != 0 ? interfaceIndex : entry.interfaceIndex;
                if (idx != 0 && if_indextoname(idx, ifName)) {
                    ip = [NSString stringWithFormat:@"%@%%%s", ip, ifName];
                }
            }
            if (flags & kDNSServiceFlagsAdd) {
                if (![entry.ipv6Addrs containsObject:ip]) {
                    [entry.ipv6Addrs addObject:ip];
                }
            } else {
                [entry.ipv6Addrs removeObject:ip];
            }
        }
    }

    if (!(flags & kDNSServiceFlagsMoreComing)) {
        SNPEmitBonjourPeerUpdate(entry);
    }
}

static void SNPResolveCallback(DNSServiceRef sdRef,
                               DNSServiceFlags flags,
                               uint32_t interfaceIndex,
                               DNSServiceErrorType errorCode,
                               const char *fullname,
                               const char *hosttarget,
                               uint16_t port,
                               uint16_t txtLen,
                               const unsigned char *txtRecord,
                               void *context) {
    (void)sdRef;
    (void)flags;
    (void)fullname;
    SNPBonjourEntry *entry = (__bridge SNPBonjourEntry *)context;
    if (!entry || entry.generation != snpBonjourGeneration) return;
    if (errorCode != kDNSServiceErr_NoError) {
        if (errorCode == kDNSServiceErr_PolicyDenied) {
            SNPDeviceSyncDiscoveryError((int)errorCode);
        }
        return;
    }

    NSString *ver = SNPExtractTXTString(txtLen, txtRecord, "v");
    NSString *peerID = SNPExtractTXTString(txtLen, txtRecord, "id");
    if (![ver isEqualToString:@"1"] || peerID.length == 0) {
        return;
    }
    entry.peerID = peerID;
    entry.peerName = SNPExtractTXTString(txtLen, txtRecord, "name") ?: entry.serviceName;
    entry.peerIcon = SNPExtractTXTString(txtLen, txtRecord, "icon") ?: @"laptop";
    entry.hostTarget = hosttarget ? [NSString stringWithUTF8String:hosttarget] : nil;
    entry.port = ntohs(port);
    entry.interfaceIndex = interfaceIndex;

    // Resolve finished; stop the one-shot resolve query and resolve A/AAAA records.
    if (entry.resolveRef) {
        DNSServiceRefDeallocate(entry.resolveRef);
        entry.resolveRef = NULL;
    }
    if (entry.addrRef) {
        DNSServiceRefDeallocate(entry.addrRef);
        entry.addrRef = NULL;
    }
    [entry.ipv4Addrs removeAllObjects];
    [entry.ipv6Addrs removeAllObjects];

    if (!hosttarget || hosttarget[0] == '\0') return;
    DNSServiceRef addrRef = NULL;
    DNSServiceErrorType err = DNSServiceGetAddrInfo(
        &addrRef,
        0,
        interfaceIndex,
        kDNSServiceProtocol_IPv4 | kDNSServiceProtocol_IPv6,
        hosttarget,
        SNPAddrInfoCallback,
        (__bridge void *)entry
    );
    if (err == kDNSServiceErr_NoError && addrRef) {
        DNSServiceSetDispatchQueue(addrRef, snpBonjourQueue());
        entry.addrRef = addrRef;
    } else if (err == kDNSServiceErr_PolicyDenied) {
        SNPDeviceSyncDiscoveryError((int)err);
    }
}

static void SNPBrowseCallback(DNSServiceRef sdRef,
                              DNSServiceFlags flags,
                              uint32_t interfaceIndex,
                              DNSServiceErrorType errorCode,
                              const char *serviceName,
                              const char *regtype,
                              const char *replyDomain,
                              void *context) {
    (void)sdRef;
    uint64_t gen = (uint64_t)(uintptr_t)context;
    if (gen != snpBonjourGeneration) return;
    if (errorCode != kDNSServiceErr_NoError) {
        if (errorCode == kDNSServiceErr_PolicyDenied) {
            SNPDeviceSyncDiscoveryError((int)errorCode);
        }
        return;
    }
    if (!serviceName || !regtype || !replyDomain) return;

    NSString *key = [NSString stringWithFormat:@"%s\t%s\t%s\t%u", serviceName, regtype, replyDomain, interfaceIndex];
    if (flags & kDNSServiceFlagsAdd) {
        SNPBonjourEntry *existing = snpBonjourEntries[key];
        if (existing) {
            [existing cancelQueries];
        }
        SNPBonjourEntry *entry = [[SNPBonjourEntry alloc] init];
        entry.key = key;
        entry.serviceName = [NSString stringWithUTF8String:serviceName];
        entry.regtype = [NSString stringWithUTF8String:regtype];
        entry.domain = [NSString stringWithUTF8String:replyDomain];
        entry.interfaceIndex = interfaceIndex;
        entry.generation = gen;
        snpBonjourEntries[key] = entry;

        DNSServiceRef resolveRef = NULL;
        DNSServiceErrorType err = DNSServiceResolve(
            &resolveRef,
            0,
            interfaceIndex,
            serviceName,
            regtype,
            replyDomain,
            SNPResolveCallback,
            (__bridge void *)entry
        );
        if (err == kDNSServiceErr_NoError && resolveRef) {
            DNSServiceSetDispatchQueue(resolveRef, snpBonjourQueue());
            entry.resolveRef = resolveRef;
        } else if (err == kDNSServiceErr_PolicyDenied) {
            SNPDeviceSyncDiscoveryError((int)err);
        }
    } else {
        SNPBonjourEntry *removed = snpBonjourEntries[key];
        if (removed) {
            NSString *removedPeerID = removed.peerID;
            [removed cancelQueries];
            [snpBonjourEntries removeObjectForKey:key];
            if (removedPeerID.length > 0) {
                BOOL stillPresent = NO;
                for (SNPBonjourEntry *other in snpBonjourEntries.allValues) {
                    if ([other.peerID isEqualToString:removedPeerID]) {
                        stillPresent = YES;
                        break;
                    }
                }
                if (!stillPresent) {
                    SNPDeviceSyncPeerDown((char *)removedPeerID.UTF8String);
                }
            }
        }
    }
}

static void SNPRegisterCallback(DNSServiceRef sdRef,
                                DNSServiceFlags flags,
                                DNSServiceErrorType errorCode,
                                const char *name,
                                const char *regtype,
                                const char *domain,
                                void *context) {
    (void)sdRef;
    (void)flags;
    (void)name;
    (void)regtype;
    (void)domain;
    uint64_t gen = (uint64_t)(uintptr_t)context;
    if (gen != snpBonjourGeneration) return;
    if (errorCode != kDNSServiceErr_NoError) {
        SNPDeviceSyncDiscoveryError((int)errorCode);
    }
}

static void SNPStopBrowseOnQueue(void) {
    if (snpBrowseRef) {
        DNSServiceRefDeallocate(snpBrowseRef);
        snpBrowseRef = NULL;
    }
    for (SNPBonjourEntry *entry in snpBonjourEntries.allValues) {
        [entry cancelQueries];
    }
    [snpBonjourEntries removeAllObjects];
}

void SNPDeviceSyncStopBrowse(void) {
    dispatch_sync(snpBonjourQueue(), ^{
        SNPStopBrowseOnQueue();
    });
}

static void SNPStopBonjourOnQueue(void) {
    snpBonjourGeneration++;
    SNPStopBrowseOnQueue();
    if (snpRegisterRef) {
        DNSServiceRefDeallocate(snpRegisterRef);
        snpRegisterRef = NULL;
    }
}

static DNSServiceErrorType SNPStartBrowseOnQueue(uint64_t gen) {
    DNSServiceRef browseRef = NULL;
    DNSServiceErrorType err = DNSServiceBrowse(
        &browseRef,
        0,
        kDNSServiceInterfaceIndexAny,
        "_sniptick._tcp",
        NULL,
        SNPBrowseCallback,
        (void *)(uintptr_t)gen
    );
    if (err == kDNSServiceErr_NoError && browseRef) {
        DNSServiceSetDispatchQueue(browseRef, snpBonjourQueue());
        snpBrowseRef = browseRef;
    }
    return err;
}

int SNPDeviceSyncStartBonjour(const char *deviceID, const char *name, const char *icon, int port) {
    if (!deviceID || port <= 0 || port > 65535) return -1;
    NSString *nsID = [NSString stringWithUTF8String:deviceID];
    NSString *nsName = name ? [NSString stringWithUTF8String:name] : @"Mac";
    NSString *nsIcon = icon ? [NSString stringWithUTF8String:icon] : @"laptop";

    __block DNSServiceErrorType result = kDNSServiceErr_NoError;
    dispatch_sync(snpBonjourQueue(), ^{
        if (!snpBonjourEntries) {
            snpBonjourEntries = [NSMutableDictionary dictionary];
        }
        SNPStopBonjourOnQueue();
        uint64_t gen = snpBonjourGeneration;

        TXTRecordRef txt;
        TXTRecordCreate(&txt, 0, NULL);
        TXTRecordSetValue(&txt, "v", 1, "1");
        const char *idUTF8 = nsID.UTF8String;
        if (idUTF8 && strlen(idUTF8) <= 255) {
            TXTRecordSetValue(&txt, "id", (uint8_t)strlen(idUTF8), idUTF8);
        }
        const char *iconUTF8 = nsIcon.UTF8String;
        if (iconUTF8 && strlen(iconUTF8) <= 32) {
            TXTRecordSetValue(&txt, "icon", (uint8_t)strlen(iconUTF8), iconUTF8);
        }
        // Truncate advertised name safely to <= 96 UTF-8 bytes for TXT record.
        NSData *nameData = [nsName dataUsingEncoding:NSUTF8StringEncoding];
        if (nameData.length > 96) {
            NSString *trimmed = nsName;
            while (trimmed.length > 0 && [trimmed lengthOfBytesUsingEncoding:NSUTF8StringEncoding] > 96) {
                trimmed = [trimmed substringToIndex:trimmed.length - 1];
            }
            nameData = [trimmed dataUsingEncoding:NSUTF8StringEncoding];
        }
        if (nameData.length > 0 && nameData.length <= 255) {
            TXTRecordSetValue(&txt, "name", (uint8_t)nameData.length, nameData.bytes);
        }

        DNSServiceRef regRef = NULL;
        result = DNSServiceRegister(
            &regRef,
            0,
            kDNSServiceInterfaceIndexAny,
            NULL,
            "_sniptick._tcp",
            NULL,
            NULL,
            htons((uint16_t)port),
            TXTRecordGetLength(&txt),
            TXTRecordGetBytesPtr(&txt),
            SNPRegisterCallback,
            (void *)(uintptr_t)gen
        );
        TXTRecordDeallocate(&txt);

        if (result != kDNSServiceErr_NoError) {
            if (result == kDNSServiceErr_PolicyDenied) {
                SNPDeviceSyncDiscoveryError((int)result);
            }
            return;
        }
        DNSServiceSetDispatchQueue(regRef, snpBonjourQueue());
        snpRegisterRef = regRef;

        DNSServiceErrorType browseErr = SNPStartBrowseOnQueue(gen);
        if (browseErr != kDNSServiceErr_NoError) {
            result = browseErr;
            if (browseErr == kDNSServiceErr_PolicyDenied) {
                SNPDeviceSyncDiscoveryError((int)browseErr);
            }
        }
    });
    return (int)result;
}

void SNPDeviceSyncStopBonjour(void) {
    dispatch_sync(snpBonjourQueue(), ^{
        SNPStopBonjourOnQueue();
    });
}

void SNPDeviceSyncRescanBonjour(void) {
    dispatch_async(snpBonjourQueue(), ^{
        if (!snpRegisterRef) return;
        DNSServiceErrorType err = SNPStartBrowseOnQueue(snpBonjourGeneration);
        if (err != kDNSServiceErr_NoError && err == kDNSServiceErr_PolicyDenied) {
            SNPDeviceSyncDiscoveryError((int)err);
        }
    });
}

#pragma mark - Sleep & Network Change Observers

static dispatch_queue_t snpNetPathQueue(void) {
    static dispatch_queue_t q = nil;
    static dispatch_once_t onceToken;
    dispatch_once(&onceToken, ^{
        q = dispatch_queue_create("dev.sniptick.lan-sync.netpath", DISPATCH_QUEUE_SERIAL);
    });
    return q;
}

static id snpSleepObserver = nil;
static nw_path_monitor_t snpPathMonitor = nil;
static BOOL snpPathMonitorSawInitial = NO;

void SNPDeviceSyncStartLifecycleObservers(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!snpSleepObserver) {
            snpSleepObserver = [[[NSWorkspace sharedWorkspace] notificationCenter]
                addObserverForName:NSWorkspaceWillSleepNotification
                            object:nil
                             queue:NSOperationQueue.mainQueue
                        usingBlock:^(NSNotification *note) {
                            (void)note;
                            SNPDeviceSyncWillSleep();
                        }];
        }
        if (!snpPathMonitor) {
            snpPathMonitorSawInitial = NO;
            snpPathMonitor = nw_path_monitor_create();
            nw_path_monitor_set_queue(snpPathMonitor, snpNetPathQueue());
            nw_path_monitor_set_update_handler(snpPathMonitor, ^(nw_path_t path) {
                (void)path;
                if (!snpPathMonitorSawInitial) {
                    snpPathMonitorSawInitial = YES;
                    return;
                }
                SNPDeviceSyncNetworkChanged();
            });
            nw_path_monitor_start(snpPathMonitor);
        }
    });
}

void SNPDeviceSyncStopLifecycleObservers(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (snpSleepObserver) {
            [[[NSWorkspace sharedWorkspace] notificationCenter] removeObserver:snpSleepObserver];
            snpSleepObserver = nil;
        }
        if (snpPathMonitor) {
            nw_path_monitor_cancel(snpPathMonitor);
            snpPathMonitor = nil;
        }
    });
}
