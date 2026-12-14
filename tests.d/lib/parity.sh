# Capture a common CLI contract on both sides, in fresh isolated fixtures.

parity_setup() {
    local script=$1
    if [[ -z ${LACTL_CASE_ROOT:-} ]]; then
        local base="${LACTL_FIXTURE_ROOT:?}/${SMOKEY_TEST_DIR##*/}"
        local failed=0
        # Run both sides even if one of them cannot produce a complete recording.
        run_isolated_fixture "$base/reference" "${LACTL_REFERENCE_BINARY:?}" "$script" || failed=1
        run_isolated_fixture "$base/candidate" "${TEST_BINARY:?}" "$script" || failed=1
        if (( failed )); then
            echo 'At least one side failed to record its observations.' >&2
        fi
        if ! diff -ru -- "$base/reference/observations" "$base/candidate/observations"; then
            failed=1
        fi
        exit "$failed"
    fi

    setup_fixture "$script"
    observations="$root/observations"
    mkdir -p "$observations"
    # Replace only this side's exact work directory. All other bytes are observable.
    root_pattern=$(printf '%s\n' "$root" | sed 's/[][\.^$*|\\]/\\&/g')
}

record_cli() {
    local name=$1 exit_code=0
    shift
    invoke "$@" || exit_code=$?
    if (( exit_code >= 124 )); then
        printf 'Unable to capture %s (status %s).\n' "$name" "$exit_code" >&2
        return 1
    fi
    printf '%s\n' "$exit_code" > "$observations/$name.exit"
    sed "s|$root_pattern|@FIXTURE@|g" "$root/out" > "$observations/$name.stdout"
    sed "s|$root_pattern|@FIXTURE@|g" "$root/err" > "$observations/$name.stderr"
}

record_launch() {
    local name=$1 subcommand=$2
    shift 2
    observe_codex "$subcommand" "$@"
    # Strip trace metadata. Compare the executable and captured argv.
    sed -E -e 's@, 0x[[:xdigit:]]+ /\* [0-9]+ vars \*/\) += 0$@)@' \
        -e "s|$root_pattern|@FIXTURE@|g" \
        "$root/codex-launches" > "$observations/$name.execve"
}

record_state() {
    local name=$1 store key folder file
    {
        printf '[runtime policy]\n'
        sed "s|$root_pattern|@FIXTURE@|g" "$config"

        # Snapshot only synthetic test-store data, never native session or auth files.
        for store in lactl-test lactl-test-alt; do
            printf '\n[bindings %s]\n' "$store"
            vaultline secret glob --raw "$store:codex.context.*.id" | sort > "$root/observed-keys"
            while IFS= read -r key; do
                printf '%s=' "$key"
                vaultline secret get "$key"
            done < "$root/observed-keys"
        done

        for folder in "$XDG_DATA_HOME/jeff/specialists" "$XDG_RUNTIME_DIR" \
            "$XDG_STATE_HOME/codex-ctl/pending" "$project" "$root/nested folder"; do
            printf '\n[files %s]\n' "${folder#"$root"/}"
            if [[ -d $folder ]]; then
                find "$folder" -mindepth 1 -printf '%y %P\n' | sort
            fi
        done

        if [[ -d $XDG_DATA_HOME/jeff/specialists ]]; then
            for file in "$XDG_DATA_HOME/jeff/specialists/"*.json; do
                [[ -f $file ]] || continue
                printf '\n[registry %s]\n' "${file##*/}"
                sed "s|$root_pattern|@FIXTURE@|g" "$file"
            done
        fi
    } > "$observations/$name.state"
}
