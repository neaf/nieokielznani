#!/bin/sh
# Usage: deploy/deploy.sh <host-or-ip> <key.pem>   (run from booking/)
set -eu
HOST=$1
KEY=$2
SSH="ssh -i $KEY -o StrictHostKeyChecking=accept-new"
ARCH=$($SSH "ec2-user@$HOST" uname -m | sed "s/x86_64/amd64/; s/aarch64/arm64/")
GOOS=linux GOARCH=$ARCH go build -o booking-linux .
scp -i "$KEY" -o StrictHostKeyChecking=accept-new booking-linux .env "ec2-user@$HOST:/tmp/"
$SSH "ec2-user@$HOST" 'sudo install -o booking -m 755 /tmp/booking-linux /opt/booking/booking \
  && sudo install -o booking -m 600 /tmp/.env /opt/booking/.env \
  && rm /tmp/booking-linux /tmp/.env \
  && sudo systemctl restart booking && sleep 2 && systemctl is-active booking && curl -s http://127.0.0.1:8080/healthz'
echo
