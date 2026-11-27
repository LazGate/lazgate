#!/bin/sh
set -eu
umask 077
mkdir -p /credentials
if [ ! -s /credentials/root-password ]; then openssl rand -hex 24 > /credentials/root-password; fi
printf 'root:%s\n' "$(cat /credentials/root-password)" | chpasswd
ssh-keygen -A
exec /sbin/init
