#!/usr/bin/env bash
# Publishes a release on GitHub, the public mirror, with the files of the Forgejo release.
#
#   GH_REPO=owner/omm8 GH_TOKEN=... tools/github-release.sh TAG DIR NOTES
#
# DIR holds the release's files (build/dist), NOTES its notes (the changelog's section). CI runs
# it on a v* tag after the Forgejo release (md/releases.md); it can be run again by hand. GH_TOKEN
# is a fine-grained token for that repository only, with Contents: read and write.
#
# Forgejo's push mirror brings the tag to GitHub: this waits for it (GH_TAG_WAIT seconds, 600 by
# default), and checks that it is the same tag, so the release never makes a tag of its own that
# the mirror would then replace. The release is made as a draft, its files are uploaded, and only
# then is it published: nobody sees it half done. A published release is left alone; a draft
# left by a failed run is deleted and made again. Without GH_REPO or GH_TOKEN it does nothing.
set -euo pipefail

if [ $# -ne 3 ]; then
	echo "usage: GH_REPO=owner/repo GH_TOKEN=... $0 TAG DIR NOTES" >&2
	exit 2
fi
tag=$1 dir=$2 notes=$3

if [ -z "${GH_REPO:-}" ] || [ -z "${GH_TOKEN:-}" ]; then
	echo "No GH_REPO or GH_TOKEN: not publishing $tag on GitHub."
	exit 0
fi

# The binaries' licenses ask for the notices of the code they link with every copy (md/releases.md).
if [ ! -s "$dir/THIRD_PARTY_LICENSES" ]; then
	echo "$dir has no THIRD_PARTY_LICENSES, which goes with the binaries: make dist writes it." >&2
	exit 1
fi

# GH_API and GH_UPLOADS point elsewhere for a test.
api=${GH_API:-https://api.github.com}/repos/$GH_REPO
uploads=${GH_UPLOADS:-https://uploads.github.com}/repos/$GH_REPO

# The token goes in a header file, not on curl's command line where ps would show it.
headers=$(mktemp)
body=$(mktemp)
payload=$(mktemp)
trap 'rm -f "$headers" "$body" "$payload"' EXIT
chmod 600 "$headers"
printf '%s\n' \
	"Authorization: Bearer $GH_TOKEN" \
	"Accept: application/vnd.github+json" \
	"X-GitHub-Api-Version: 2022-11-28" > "$headers"

# call METHOD URL [CURL ARGS...]: the response body goes to $body, the HTTP status to stdout.
call() {
	local method=$1 url=$2
	shift 2
	curl -sS -o "$body" -w '%{http_code}' -X "$method" -H @"$headers" "$@" "$url"
}

# ok STATUS WHAT: fails with GitHub's answer unless STATUS is 2xx.
ok() {
	case $1 in
	2??) ;;
	*)
		echo "GitHub refused to $2 (HTTP $1):" >&2
		cat "$body" >&2
		echo >&2
		exit 1
		;;
	esac
}

version=${tag#v}
prerelease=false
latest=true
if [[ $version == *-* ]]; then
	prerelease=true
	latest=false
fi

# The tag, as the mirror pushed it: on the same commit as here. Commits are compared, not tag
# objects, since a CI checkout may fetch an annotated tag as a lightweight one.
want=$(git rev-parse "refs/tags/$tag^{commit}")
wait=${GH_TAG_WAIT:-600}
start=$SECONDS
while :; do
	status=$(call GET "$api/git/ref/tags/$tag")
	if [ "$status" = 200 ]; then
		got=$(jq -r .object.sha "$body")
		if [ "$(jq -r .object.type "$body")" = tag ]; then
			ok "$(call GET "$api/git/tags/$got")" "read the tag object $got"
			got=$(jq -r .object.sha "$body")
		fi
		[ "$got" = "$want" ] && break
		echo "GitHub's $tag is $got, not $want (yet): waiting for the mirror."
	elif [ "$status" != 404 ]; then
		ok "$status" "read the tag $tag"
	fi
	if [ $((SECONDS - start)) -ge "$wait" ]; then
		echo "$tag did not reach GitHub as $want within ${wait}s: sync the push mirror, then run this again." >&2
		exit 1
	fi
	sleep 15
done

# A release for this tag already? Drafts have no tag yet, so look through the list.
status=$(call GET "$api/releases?per_page=100")
ok "$status" "list the releases"
existing=$(jq -c --arg t "$tag" 'map(select(.tag_name == $t)) | first // empty' "$body")
if [ -n "$existing" ]; then
	id=$(jq -r .id <<< "$existing")
	if [ "$(jq -r .draft <<< "$existing")" = false ]; then
		echo "GitHub already has the release $tag: leaving it alone."
		exit 0
	fi
	echo "Deleting the draft of $tag left by an earlier run."
	ok "$(call DELETE "$api/releases/$id")" "delete the draft $id"
fi

jq -n --arg tag "$tag" --arg name "omm8 $version" --rawfile notes "$notes" \
	--argjson prerelease "$prerelease" \
	'{tag_name: $tag, name: $name, body: $notes, draft: true, prerelease: $prerelease}' > "$payload"
status=$(call POST "$api/releases" --data-binary @"$payload")
ok "$status" "create the draft of $tag"
id=$(jq -r .id "$body")

for file in "$dir"/*; do
	[ -f "$file" ] || continue
	name=$(basename "$file")
	status=$(call POST "$uploads/releases/$id/assets?name=$name" \
		-H "Content-Type: application/octet-stream" --data-binary @"$file")
	ok "$status" "upload $name"
	echo "Uploaded $name."
done

status=$(call PATCH "$api/releases/$id" \
	--data-binary "{\"draft\": false, \"make_latest\": \"$latest\"}")
ok "$status" "publish $tag"
echo "Published $(jq -r .html_url "$body")"
