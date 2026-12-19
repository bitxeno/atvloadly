#!/bin/sh
# The Dockerfile replaces @APP_NAME@ with the binary name.

# Prevent repeated crashes from filling /data with core dumps (#116).
ulimit -c 0
mkdir -p /data/lockdown
mkdir -p /data/PlumeImpactor
mkdir -p /data/PlumeImpactor/pairing_files
mkdir -p $HOME/.config
[ ! -e "$HOME/.config/PlumeImpactor" ] && ln -s /data/PlumeImpactor $HOME/.config/PlumeImpactor

if [ -d "/keep/lib" ]; then
    rm -rf /data/PlumeImpactor/lib
    cp -rf /keep/lib /data/PlumeImpactor/lib
    rm -rf /keep/lib
fi

if [ -d "/keep/DeveloperDiskImages" ]; then
    rm -rf /data/DeveloperDiskImages
    cp -rf /keep/DeveloperDiskImages /data/DeveloperDiskImages
fi

if [ ! -f "/data/config.yaml" ]; then
    cp /keep/config.yaml /data/config.yaml
fi

/etc/init.d/usbmuxd start

# exec, so the server is PID 1 and gets the SIGTERM from docker stop.
# CONFIG_FILE lets an image built on this one run the server from another
# config file. /data/config.yaml is still created above either way.
exec /usr/bin/@APP_NAME@ server -p ${SERVICE_PORT:-80} -c "${CONFIG_FILE:-/data/config.yaml}"
