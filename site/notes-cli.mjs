#!/usr/bin/env node
// A release's notes grouped by area (notes.mjs), for yetone/magpie-releases'
// scripts/notes.sh, which asks DeepSeek and runs this in a checkout of
// yetone/magpie:
//
//   node site/notes-cli.mjs prompt <from>..<to>
//     what to ask DeepSeek for the commits' entries
//   node site/notes-cli.mjs render <from>..<to> <state> < answer
//     the English notes from DeepSeek's answer, the entries kept in the
//     file state for the Chinese; exit 2 when the answer has none (notes.sh
//     then asks for the plain changelog as before)
//   node site/notes-cli.mjs zhprompt <state>
//     what to ask DeepSeek for the entries in Chinese
//   node site/notes-cli.mjs zhrender <state> < answer
//     the Chinese notes, the same headings in the GUI's Chinese; exit 2
//     when the answer isn't one line for each entry
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { prompt, entries, render, zhPrompt, zhTexts } from "./notes.mjs";
import { isMain } from "./entry.mjs";

// subjects are the range's commit subjects as notes.sh lists them
export const subjects = (range) =>
  execFileSync("git", ["log", range, "--pretty=format:%s", "--no-merges"], { encoding: "utf8", maxBuffer: 1 << 28 }).split("\n").filter(Boolean);

const stdin = () => readFileSync(0, "utf8");

export function main(argv) {
  const [cmd, a, b] = argv;
  if (cmd === "prompt" && a) return void process.stdout.write(prompt(subjects(a)) + "\n");
  if (cmd === "render" && a && b) {
    const list = entries(stdin(), subjects(a));
    if (!list) return 2;
    writeFileSync(b, JSON.stringify(list));
    process.stdout.write(render(list) + "\n");
    return 0;
  }
  if (cmd === "zhprompt" && a) return void process.stdout.write(zhPrompt(JSON.parse(readFileSync(a, "utf8"))) + "\n");
  if (cmd === "zhrender" && a) {
    const list = JSON.parse(readFileSync(a, "utf8"));
    const texts = zhTexts(stdin(), list);
    if (!texts) return 2;
    process.stdout.write(render(list, "zh", texts) + "\n");
    return 0;
  }
  process.stderr.write("usage: notes-cli.mjs prompt <range> | render <range> <state> | zhprompt <state> | zhrender <state>\n");
  return 1;
}

if (isMain(import.meta.url)) process.exitCode = main(process.argv.slice(2)) || 0;
