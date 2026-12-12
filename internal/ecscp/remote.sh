set -eu
umask 077
tmp=
cleanup() {
    if [ -n "$tmp" ]; then
        rm -rf "$tmp"
        tmp=
    fi
}
trap cleanup EXIT
fail() {
    cleanup
    printf "\nSSMM_ERROR %s\n" "$1"
    exit 1
}
for tool in stty base64 sha256sum mktemp; do
    command -v "$tool" >/dev/null || fail "missing $tool"
done
direction=$1
kind=$2
remote=$(printf "%s" "$3" | base64 -d)
name=$(printf "%s" "$4" | base64 -d)
if [ "$kind" = tree ]; then
    command -v tar >/dev/null || fail "missing tar"
fi
stty raw -echo || fail "cannot configure terminal"
if [ "$direction" = upload ]; then
    command -v head >/dev/null || fail "missing head"
    if [ -d "$remote" ]; then remote=$remote/$name; fi
    if [ -L "$remote" ] || { [ -e "$remote" ] && { [ "$kind" = tree ] || [ ! -f "$remote" ]; }; }; then
        fail "destination already exists or is not a regular file"
    fi
    parent=${remote%/*}
    tmp=$(mktemp -d "$parent/.ssmm.XXXXXX") || fail "cannot create staging directory"
    printf "\nSSMM_READY\n"
    head -c "$5" | base64 -d > "$tmp/data" || fail "base64 decode failed"
    IFS= read -r expected || fail "missing checksum"
    sum=$(sha256sum < "$tmp/data") || fail "checksum failed"
    [ "${sum%% *}" = "$expected" ] || fail "checksum mismatch"
    src=$tmp/data
    if [ "$kind" = tree ]; then
        mkdir "$tmp/tree"
        tar -xf "$src" -C "$tmp/tree" || fail "cannot unpack directory"
        src=$tmp/tree
    fi
    mv -T "$src" "$remote" || fail "cannot install destination"
else
    [ ! -L "$remote" ] || fail "symbolic links are not supported"
    if [ "$kind" = tree ]; then
        [ -d "$remote" ] || fail "source is not a directory"
        tmp=$(mktemp -d) || fail "cannot create staging directory"
            tar -cf "$tmp/data" -C "$remote" . || fail "cannot archive directory"
        remote=$tmp/data
    fi
    [ -f "$remote" ] || fail "expected a regular file (use --recursive for directories)"
    sum=$(sha256sum < "$remote") || fail "cannot read source"
    printf "\nSSMM_DATA %s\n" "${sum%% *}"
    base64 < "$remote" || fail "base64 encode failed"
fi
cleanup
printf "\nSSMM_DONE\n"
