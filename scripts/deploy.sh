#!/bin/sh
# Synology のホストには git が入っていないため、コンテナで pull する
set -e
cd /volume1/docker/nazobu

sudo docker run --rm \
  -v /volume1/docker/nazobu:/repo \
  -w /repo \
  mirror.gcr.io/alpine/git \
  -c safe.directory=/repo pull origin main

sudo docker compose -f compose.yaml -f compose.prod.yaml up -d

# bind mount したソースの変更は up -d では検知されない
sudo docker compose -f compose.yaml -f compose.prod.yaml up -d --force-recreate --no-deps backend frontend
