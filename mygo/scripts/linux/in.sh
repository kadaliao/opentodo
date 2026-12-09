#!/bin/sh
# Runs a command inside the session session.sh started.
. /tmp/session.env
exec "$@"
