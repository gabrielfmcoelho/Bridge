// Run: node --test src/lib/markdown.test.ts
import { test } from "node:test";
import assert from "node:assert/strict";
import { renderMarkdown } from "./markdown.ts";

// The output goes on the public /share page: wiki pages and backlog
// descriptions written by people with no stake in the guest's safety.

test("renderMarkdown: no scripts, handlers or script links", () => {
  const html = renderMarkdown(
    `<script>alert(1)</script><img src=x onerror="alert(1)"> <iframe src="https://evil.example"></iframe>\n\n[x](javascript:alert(1))\n\n<a href="javascript:alert(2)">y</a>`,
  );
  // A script URL may remain as inert text; it must never be a link's target.
  for (const bad of ["<script", "onerror", 'href="javascript:', "<iframe"]) assert.ok(!html.includes(bad), `${bad} survived: ${html}`);
});

test("renderMarkdown: nothing a guest could type a passphrase into and send away", () => {
  const html = renderMarkdown(
    `<form action="https://evil.example"><input name="passphrase"><button>Entrar</button><textarea></textarea><select><option>a</option></select></form>`,
  );
  for (const bad of ["<form", "<button", "<textarea", "<select", "evil.example"]) assert.ok(!html.includes(bad), `${bad} survived: ${html}`);
});

test("renderMarkdown: no styling that could cover the page", () => {
  const html = renderMarkdown(`<div style="position:fixed;inset:0;background:#fff">Sessão expirada</div><style>body{display:none}</style>`);
  assert.ok(!html.includes("style"), html);
  assert.ok(html.includes("Sessão expirada")); // the text stays, harmless
});

test("renderMarkdown: a specification still reads as one", () => {
  const html = renderMarkdown("## Critérios\n\n- [x] entrar com gov.br\n- [ ] sair\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n[docs](https://example.org) `code`");
  for (const kept of ["<h2", "<li", 'type="checkbox"', "<table", 'href="https://example.org"', "<code>"]) {
    assert.ok(html.includes(kept), `${kept} was lost: ${html}`);
  }
});
