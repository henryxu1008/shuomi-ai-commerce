#!/bin/sh
set -eu
export PATH="/arena/bin:$PATH"
exec dockerd --host=unix:///arena/daemon.sock --pidfile=/arena/dockerd.pid \
 --data-root=/arena/data --exec-root=/arena/run --storage-driver=vfs \
 --bridge=none --iptables=false --ip6tables=false --ip-forward=false --ip-masq=false \
 --label io.shuomi.retained.isolated=version-switch >>/arena/daemon.log 2>&1
