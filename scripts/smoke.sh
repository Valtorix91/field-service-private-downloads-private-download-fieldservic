#!/bin/sh
set -eu

: "${SESSION_ID:?set SESSION_ID to a technician session}"

curl --fail-with-body \
  --request POST \
  --header 'Content-Type: application/json' \
  --data "{\"work_order_id\":\"wo_42\",\"photo_id\":\"photo_3\",\"session_id\":\"${SESSION_ID}\",\"dispatch_status\":\"dispatched\",\"follow_up_required\":true}" \
  http://localhost:8080/work-order-photo-links
