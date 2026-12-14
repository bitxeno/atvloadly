import assert from "node:assert/strict";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

// Root-absolute URLs break when a reverse proxy serves the UI under a path
// prefix. Axios request URLs in src/api/api.js can keep "/api/..." because the
// axios baseURL in utils/request.js is relative; anything else in that file
// (such as a URL for a form post) must be relative itself.
const root = fileURLToPath(new URL("../src", import.meta.url));

function sourceFiles(dir) {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return sourceFiles(path);
    return /\.(vue|js|mjs|css)$/.test(name) ? [path] : [];
  });
}

const forbidden = [
  { pattern: /(["'`])\/(api|apps|ws|img|assets)\//, why: "root-absolute app URL" },
  { pattern: /location\.host\b/, why: "location.host drops the path prefix" },
  { pattern: /href="\/"/, why: "link to the server root" },
  { pattern: /url\(\s*['"]?\//, why: "root-absolute CSS url()" },
];

test("sources build no root-absolute URLs", () => {
  const problems = [];
  for (const file of sourceFiles(root)) {
    const rel = relative(root, file);
    const isApi = rel === join("api", "api.js");
    readFileSync(file, "utf8").split("\n").forEach((line, i) => {
      if (isApi && /^\s*url:\s*["'`]\/api\//.test(line)) return;
      for (const { pattern, why } of forbidden) {
        if (pattern.test(line)) problems.push(`${rel}:${i + 1}: ${why}: ${line.trim()}`);
      }
    });
  }
  assert.deepEqual(problems, []);
});

test("API requests are relative to the page", () => {
  const request = readFileSync(join(root, "utils", "request.js"), "utf8");
  assert.match(request, /baseURL:\s*"\.\/"/);
});
