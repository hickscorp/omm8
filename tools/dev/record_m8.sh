#!/bin/sh
# Record the M8's USB audio for SECONDS into OUT (.mp3 or .wav), through PipeWire.
#   tools/dev/record_m8.sh SECONDS OUT &   then start playback; it stops by itself.
# ffmpeg reads no keys (-nostdin): a background job that sets up the terminal is stopped.
secs=$1 out=$2
src=$(pactl list short sources | awk '/alsa_input.usb-Dirtywave_M8/ {print $2; exit}')
[ -n "$src" ] || { echo "no M8 audio input in PipeWire" >&2; exit 1; }
wav=${out%.*}.wav
timeout "$secs" parecord -d "$src" --file-format=wav --format=s24le --rate=44100 --channels=2 "$wav"
case $out in
  *.mp3) ffmpeg -nostdin -loglevel error -y -i "$wav" -af "loudnorm=I=-16:TP=-1.5" -b:a 192k "$out" && rm -f "$wav" ;;
esac
