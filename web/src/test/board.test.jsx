import { describe, expect, it } from "vitest";
import { renderToStaticMarkup } from "react-dom/server";
import { cardBadges, shortDate } from "../BoardView";
import { Markdown } from "../markdown";

const html = (text) => renderToStaticMarkup(<Markdown text={text} />);

describe("cardBadges", () => {
  it("puts a due date first, then pull requests, time, local work and stale notes", () => {
    const project = { changeCount: 1, pulls: [{ number: 7 }] };
    const texts = (card) => cardBadges(card).map((b) => b.text);
    expect(texts({ ask: { kind: "time", text: "5 min" }, notesBehind: 9, project })).toEqual([
      "PR 7 open",
      "5 min",
      "1 file not committed",
      "Notes 9 days behind",
    ]);
    expect(texts({ ask: { kind: "due", text: "Due Dec 31" }, project })[0]).toBe("Due Dec 31");
    expect(texts({})).toEqual([]);
  });
});

describe("shortDate", () => {
  it("shows the year only for old dates", () => {
    const now = new Date(2027, 0, 5);
    expect(shortDate("2026-12-21", now)).toBe("Dec 21");
    expect(shortDate("2026-01-02", now)).toBe("Jan 2, 2026");
    expect(shortDate("", now)).toBe("");
  });
});

describe("Markdown", () => {
  it("renders nested bullets, wrapped lines, bold, code and web links", () => {
    expect(html("- **Do:** it\n  now\n  - run `x`\n- [site](https://a.b)")).toBe(
      '<ul><li><strong>Do:</strong> it now<ul><li>run <code>x</code></li></ul></li><li><a class="tap-link" href="https://a.b" target="_blank" rel="noreferrer">site</a></li></ul>',
    );
  });
  it("never makes HTML or script links from the notes, and shows local links as text", () => {
    expect(html("<b>x</b> [f](notes/f.md) [bad](javascript:alert)")).toBe(
      "<p>&lt;b&gt;x&lt;/b&gt; f bad</p>",
    );
  });
});
