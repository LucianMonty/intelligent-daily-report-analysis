#!/bin/zsh

docker build . -t intelligent-daily-report-analysis:latest
docker compose up --remove-orphans