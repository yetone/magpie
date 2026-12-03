---
name: gh-issues
description: Triage GitHub issues in the current repository with the GitHub REST API.
---

# GitHub issue triage

The GitHub REST API is documented at https://docs.github.com/en/rest. This
skill reads the token from `GITHUB_TOKEN`.

## List open issues

```bash
curl -s -H "Authorization: Bearer $GITHUB_TOKEN" \
  "https://api.github.com/repos/OWNER/REPO/issues?state=open" | jq '.[].title'
```

Or run `node scripts/triage.mjs OWNER/REPO`.

After creating the PR, always show the user its URL:
https://github.com/<owner>/<repo>/pull/<number>

Every time you label an issue, print the issue number and the labels you added.

Install the GitHub CLI from https://cli.github.com if `gh` is missing.
