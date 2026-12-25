#!/usr/bin/env bash
#
# Enforces that every technical debt marker (TODO, FIXME, XXX, HACK) in
# tracked source files is linked to a tracked item, and reports them.
#
# Accepted forms:
#   // TODO(TD-12): description   -> entry "### TD-12" must exist in TECH_DEBT.md
#   // FIXME(#34): description    -> GitHub issue #34
#
# Also fails when TECH_DEBT.md lists an open item that no longer appears in
# the code, so the registry does not drift from reality. Mark finished items
# as resolved by moving them under the "## Resolved" heading.
#
# Usage: scripts/check-tech-debt.sh
# When GITHUB_STEP_SUMMARY is set (GitHub Actions), a Markdown report is
# appended to it.

set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

REGISTRY="TECH_DEBT.md"
MARKERS='TODO|FIXME|XXX|HACK'
LINKED_RE="\\b(${MARKERS})\\((TD-[0-9]+|#[0-9]+)\\)"

if [ ! -f "$REGISTRY" ]; then
	echo "error: $REGISTRY not found" >&2
	exit 1
fi

# Tracked text files, excluding the registry and this script, which mention
# the markers by design.
mapfile -t files < <(git ls-files -z | tr '\0' '\n' |
	grep -vxF -e "$REGISTRY" -e "scripts/check-tech-debt.sh" |
	while IFS= read -r f; do
		[ -f "$f" ] && grep -Iq . "$f" 2>/dev/null && printf '%s\n' "$f"
	done)

all_markers=""
if [ "${#files[@]}" -gt 0 ]; then
	all_markers=$(grep -nHwE "$MARKERS" -- "${files[@]}" || true)
fi

unlinked=$(printf '%s\n' "$all_markers" | grep -vE "$LINKED_RE" | sed '/^$/d' || true)
linked=$(printf '%s\n' "$all_markers" | grep -E "$LINKED_RE" || true)

# Open registry IDs are "### TD-N" headings above the "## Resolved" heading.
open_ids=$(awk '/^## Resolved/{exit} /^### TD-[0-9]+/{match($0, /TD-[0-9]+/); print substr($0, RSTART, RLENGTH)}' "$REGISTRY" | sort -u)
all_ids=$(grep -oE '^### TD-[0-9]+' "$REGISTRY" | sed 's/^### //' | sort -u)
code_ids=$(printf '%s\n' "$linked" | grep -oE '\(TD-[0-9]+\)' | tr -d '()' | sort -u || true)

unknown_ids=$(comm -23 <(printf '%s\n' "$code_ids" | sed '/^$/d') <(printf '%s\n' "$all_ids" | sed '/^$/d'))
resolved_but_present=$(comm -12 <(printf '%s\n' "$code_ids" | sed '/^$/d') \
	<(comm -23 <(printf '%s\n' "$all_ids" | sed '/^$/d') <(printf '%s\n' "$open_ids" | sed '/^$/d')))
stale_ids=$(comm -23 <(printf '%s\n' "$open_ids" | sed '/^$/d') <(printf '%s\n' "$code_ids" | sed '/^$/d'))

count() { printf '%s\n' "$1" | sed '/^$/d' | wc -l | tr -d ' '; }

status=0
report=""
add() { report+="$1"$'\n'; }

add "## Technical debt report"
add ""
add "- Linked markers: $(count "$linked")"
add "- Open items in $REGISTRY: $(count "$open_ids")"
add ""

if [ -n "$linked" ]; then
	add "| Location | Marker |"
	add "| --- | --- |"
	while IFS= read -r line; do
		loc=$(printf '%s' "$line" | cut -d: -f1,2)
		text=$(printf '%s' "$line" | cut -d: -f3- | sed -E 's/^[[:space:]]*(\/\/|#|\/\*|\*)?[[:space:]]*//; s/\|/\\|/g')
		add "| \`$loc\` | $text |"
	done <<<"$linked"
	add ""
fi

fail_section() {
	local title="$1" body="$2"
	if [ -n "$body" ]; then
		status=1
		add "### $title"
		add ""
		add '```'
		add "$body"
		add '```'
		add ""
	fi
}

fail_section "Unlinked markers (use TODO(TD-N) or TODO(#issue))" "$unlinked"
fail_section "Markers referencing IDs missing from $REGISTRY" "$unknown_ids"
fail_section "Markers referencing IDs already under Resolved in $REGISTRY" "$resolved_but_present"
fail_section "Open $REGISTRY items with no marker left in code (move them under ## Resolved)" "$stale_ids"

printf '%s' "$report"
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
	printf '%s' "$report" >>"$GITHUB_STEP_SUMMARY"
fi

if [ "$status" -ne 0 ]; then
	echo "Technical debt check failed. See $REGISTRY for how to track debt." >&2
fi
exit "$status"
