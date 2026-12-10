import { expect, test } from "bun:test";
import { renderMarkdown } from "@/lib/markdown";

test("renders headings, bold, links and lists", () => {
  const html = renderMarkdown("## Maintenance\n\n**bold** and [site](https://example.com)\n\n- one\n- two");
  expect(html).toContain("<h2>Maintenance</h2>");
  expect(html).toContain("<strong>bold</strong>");
  expect(html).toContain('<a href="https://example.com"');
  expect(html).toContain("<ul><li>one</li><li>two</li></ul>");
});

test("escapes raw HTML instead of rendering it", () => {
  const html = renderMarkdown("<script>alert(1)</script> and <img src=x onerror=alert(1)>");
  expect(html).not.toContain("<script>");
  expect(html).not.toContain("onerror=alert(1)>");
  expect(html).toContain("&lt;script&gt;");
});

test("refuses non-http link targets", () => {
  expect(renderMarkdown("[click](javascript:alert(1))")).not.toContain("href=");
  expect(renderMarkdown("[click](javascript:alert(1))")).toContain("click");
  expect(renderMarkdown("[mail](mailto:a@example.com)")).toContain('href="mailto:a@example.com"');
});

test("code spans and fences are literal, not inline-formatted", () => {
  expect(renderMarkdown("run `**not bold**` now")).toContain("<code>**not bold**</code>");
  const fenced = renderMarkdown("```\n**raw** <b>\n```");
  expect(fenced).toContain("<pre><code>**raw** &lt;b&gt;</code></pre>");
});

test("renders ordered lists, quotes, rules and tables", () => {
  expect(renderMarkdown("1. first\n2. second")).toContain("<ol><li>first</li><li>second</li></ol>");
  expect(renderMarkdown("> quoted")).toContain("<blockquote>quoted</blockquote>");
  expect(renderMarkdown("a\n\n---\n\nb")).toContain("<hr>");
  const table = renderMarkdown("| Name | Value |\n| --- | --- |\n| uptime | 99% |");
  expect(table).toContain("<th>Name</th>");
  expect(table).toContain("<td>99%</td>");
});

test("single newlines become hard wraps like the server renderer", () => {
  expect(renderMarkdown("line one\nline two")).toBe("<p>line one<br>line two</p>");
});
