#pragma once

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

char *SNPCopyLocalComputerName(void);
char *SNPCopyLocalDeviceIcon(void);
void SNPOpenLocalNetworkSettings(void);

long SNPSilentClipboardChangeCount(void);
bool SNPSilentClipboardWritePNG(const void *bytes, size_t size, long expectedChangeCount);
bool SNPSilentClipboardWriteText(const char *text, size_t size, long expectedChangeCount);

int SNPDeviceSyncStartBonjour(const char *deviceID, const char *name, const char *icon, int port);
void SNPDeviceSyncStopBonjour(void);
void SNPDeviceSyncStopBrowse(void);
void SNPDeviceSyncRescanBonjour(void);

void SNPDeviceSyncStartLifecycleObservers(void);
void SNPDeviceSyncStopLifecycleObservers(void);
