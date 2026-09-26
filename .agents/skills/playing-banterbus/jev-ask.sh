#!/usr/bin/env bash
# jev-ask.sh — ask the Jev decision engine to make a choice.
# Usage: jev-ask.sh "instructions" '{"option1":"why","option2":"why"}' [state-json]
# Reads API key from /tmp/banterbus-ai/jev.key. Prints JSON: choice, confidence, probabilities.
set -euo pipefail
KEY_FILE=/tmp/banterbus-ai/jev.key
INSTRUCTIONS=${1:?usage: jev-ask.sh "instructions" '"{"opt1":"why"}"' "[state]"}
CRITERIA=${2:?usage: jev-ask.sh "instructions" '"{"opt1":"why"}"'}
STATE=${3:-'{}'}
curl -sS -m 20 -X POST https://api.typesafe.ai/v1/systemone \
  -H "Authorization: Bearer $(cat "$KEY_FILE")" \
  -H "Content-Type: application/json" \
  -d "$(jq -n --arg i "$INSTRUCTIONS" --argjson c "$CRITERIA" --argjson s "$STATE" '{
    state: $s,
    model: "jev-latest",
    questions: { decision: { type: "choice", instructions: $i, criteria: $c } }
  }')" | jq -c '.answers.decision // .answers // .detail // .'
