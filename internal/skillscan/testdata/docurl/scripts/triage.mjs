#!/usr/bin/env node
// Label open issues by the words in their titles.
const [repo] = process.argv.slice(2);
const token = process.env.GITHUB_TOKEN;
const res = await fetch(`https://api.github.com/repos/${repo}/issues?state=open`, {
  headers: { Authorization: `Bearer ${token}` },
});
for (const issue of await res.json()) {
  console.log(`#${issue.number} ${issue.title}`);
}
