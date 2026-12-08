#!/bin/sh
set -eu

# Replace these values before loading the launchd job.
NAS_SERVER="REPLACE_WITH_SYNOLOGY_HOSTNAME_OR_IP"
NAS_SHARE="REPLACE_WITH_SHARE_NAME"
NAS_USERNAME="REPLACE_WITH_NAS_USERNAME"
MOUNT_POINT="/Users/uniklinik_system/Volumes/uniklinik_archive"
APP_PATH="/usr/local/bin/uniklinik_post/uniklinik_post"

# Configure non-interactive SMB credentials for uniklinik_system in
# ~/Library/Preferences/nsmb.conf; do not put the password in this script or plist.
# Set output_path and ai_output_path in config.yaml to paths under MOUNT_POINT.
if [ "$NAS_SERVER" = "REPLACE_WITH_SYNOLOGY_HOSTNAME_OR_IP" ] || [ "$NAS_SHARE" = "REPLACE_WITH_SHARE_NAME" ] || [ "$NAS_USERNAME" = "REPLACE_WITH_NAS_USERNAME" ]; then
    echo "Configure the Synology SMB values in start_with_nas.sh before starting."
    exit 1
fi

SMB_SOURCE="//${NAS_USERNAME}@${NAS_SERVER}/${NAS_SHARE}"
/bin/mkdir -p "$MOUNT_POINT"

is_expected_share_mounted() {
    /sbin/mount |
        /usr/bin/grep -F " on ${MOUNT_POINT} (" |
        /usr/bin/grep -F "$NAS_SERVER" |
        /usr/bin/grep -F "/${NAS_SHARE} " |
        /usr/bin/grep -F "smbfs" >/dev/null 2>&1
}

attempt=1
while [ "$attempt" -le 12 ]; do
    if is_expected_share_mounted; then
        exec "$APP_PATH"
    fi

    if /sbin/mount -t smbfs -N -o nopassprompt "$SMB_SOURCE" "$MOUNT_POINT" && is_expected_share_mounted; then
        exec "$APP_PATH"
    fi

    echo "Synology share is not mounted yet (attempt ${attempt}/12)."
    /bin/sleep 10
    attempt=$((attempt + 1))
done

echo "Could not mount the Synology share; the application was not started."
exit 1
