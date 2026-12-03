#pragma once

enum {
    SNPLoginNotRegistered,
    SNPLoginEnabled,
    SNPLoginRequiresApproval,
    SNPLoginNotInstalled,
    SNPLoginUnavailable,
};

int SNPLoginItemStatus(void);
int SNPSetLoginItemEnabled(int enabled);
int SNPInitializeLoginItem(void);
void SNPOpenLoginItemSettings(void);
