# shellcheck shell=bash disable=SC2034 # sourced by fetch.sh and m8.sh
# Pinned downloads for omm8's tooling. Every file is checked against its
# SHA-256 before use; to upgrade, change the URL and the hash together.
# Sourced by tools/fetch.sh and tools/m8.sh.

# TyTools (tycmd: Teensy uploader used for the M8's USB firmware updates and
# reboots), from Koromix's signed Fedora repository
# (signing key D87AF5DC46A5E42C6DB46B31799F528D22D5BD05, checked on 2026-12-19).
TYTOOLS_RPM_URL="https://download.koromix.dev/rpm/tytools-0.9.9-1165.x86_64.rpm"
TYTOOLS_RPM_SHA256="79cd088a6901939aeb28e86e4ca4f07f6f76cf19ee72af15dd22ea09085a4c37"
TYCMD_SHA256="330181ffe4221de6c3f632f17fbece46565d6665ecb6accef16fdab00bbe3bab"  # usr/bin/tycmd in it

# Dirtywave M8 firmware 6.6.5 (commit d182980 of github.com/Dirtywave/M8Firmware).
M8FW_VERSION="6.6.5"
M8FW_ZIP_URL="https://github.com/Dirtywave/M8Firmware/raw/d182980f2a464127ac2b2648028671fbb204fc45/M8Firmware.zip"
M8FW_ZIP_SHA256="5a0a3c917b514d486d84a1ef53d07bcf28f220b1e30cdbec8b26fdc9def6ccb8"
M8FW_HEX_PATH="Firmware/Model02/M8_V6_6_5_MODEL02 (TyUploader).hex"  # USB flash (tycmd)
M8FW_HEX_SHA256="26e28d24ee32f8d8a9b4af92d6146df43c07e4ceaafcf9ebc0b93e386f0b5a7a"
M8FW_BIN_PATH="Firmware/Model02/M8_V6_6_5_MODEL02.bin"  # SD card update (6.6+)
M8FW_BIN_SHA256="990aa25307b0118fe9aa5b63a658f9bfc6999acaaf1eed1d1868b66a53a9b207"

# M8 operation manual v2026-04-21 (firmware 6.5.2), source of internal/reference/topics/.
MANUAL_URL="https://cdn.shopify.com/s/files/1/0455/0485/6229/files/m8_operation_manual_v20260421.pdf?v=1776791699"
MANUAL_SHA256="006360bd2a2819e900d785b8ed4bafdc14030eb74acc4add265fdaca65dbeac7"
