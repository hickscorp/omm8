#!/bin/sh
# Send one call to a running `omm8 call --fifo captures/mcp.fifo` and print its
# result, waiting for it (up to TIMEOUT_S, default 180):
#   tools/dev/mcp_send.sh OUTPUT_FILE 'TOOL {"json": "args"}' [TIMEOUT_S]
# OUTPUT_FILE is where that command's output goes; the FIFO is $OMM8_FIFO or
# captures/mcp.fifo.
out=$1 call=$2 limit=${3:-180}
fifo=${OMM8_FIFO:-captures/mcp.fifo}
# Writing to a missing FIFO would make a regular file there, which omm8
# call --fifo refuses: send nothing until omm8 has made it.
[ -p "$fifo" ] || { echo "$fifo is not a FIFO: start omm8 call --fifo $fifo first" >&2; exit 1; }
n=$(grep -c "^=== end" "$out" 2>/dev/null); n=${n:-0}
printf '%s\n' "$call" > "$fifo"
i=0
while [ "$(grep -c '^=== end' "$out")" -le "$n" ]; do
  sleep 0.2; i=$((i + 1))
  [ $i -gt $((limit * 5)) ] && { echo "timeout"; exit 1; }
done
awk -v n="$n" '/^=== end/{c++; next} c==n && !/^=== ready/' "$out"
