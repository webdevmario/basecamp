import React from "react";

// Just enough markdown for the notes the Board page shows: paragraphs, nested bullets, **bold**,
// `code` and links. Web links open; links to local files show as plain text. Everything becomes
// React elements, so nothing in the notes can run as HTML.

const INLINE = /`([^`]+)`|\*\*(.+?)\*\*|\[((?:[^\][]|\[[^\]]*\])+)\]\(([^)\s]+)\)/g;

export function inline(text) {
  const out = [];
  let at = 0;
  for (const m of text.matchAll(INLINE)) {
    if (m.index > at) out.push(text.slice(at, m.index));
    const key = m.index;
    if (m[1] !== undefined) out.push(<code key={key}>{m[1]}</code>);
    else if (m[2] !== undefined) out.push(<strong key={key}>{inline(m[2])}</strong>);
    else if (/^https?:\/\//.test(m[4]))
      out.push(
        <a key={key} className="tap-link" href={m[4]} target="_blank" rel="noreferrer">
          {inline(m[3])}
        </a>,
      );
    else out.push(...inline(m[3]).map((n, i) => <React.Fragment key={`${key}-${i}`}>{n}</React.Fragment>));
    at = m.index + m[0].length;
  }
  if (at < text.length) out.push(text.slice(at));
  return out;
}

/** Lines to blocks: { p: text } or { ul: [{ text, children: [text] }] }. Two bullet levels are plenty. */
export function blocks(md) {
  const out = [];
  let last = null; // the paragraph or bullet a wrapped line continues
  for (const line of (md || "").split("\n")) {
    const bullet = /^(\s*)(?:[-*]|\d+\.)\s+(.*)$/.exec(line);
    if (bullet) {
      const list = out.at(-1)?.ul ? out.at(-1) : (out.push({ ul: [] }), out.at(-1));
      last = { text: bullet[2], children: [] };
      if (bullet[1].length >= 2 && list.ul.length) list.ul.at(-1).children.push(last);
      else list.ul.push(last);
    } else if (!line.trim()) {
      last = null;
    } else if (last) {
      last.text += ` ${line.trim()}`;
    } else {
      last = { text: line.trim() };
      out.push({ p: last });
    }
  }
  return out;
}

export function Markdown({ text }) {
  return blocks(text).map((b, i) =>
    b.p ? (
      <p key={i}>{inline(b.p.text)}</p>
    ) : (
      <ul key={i}>
        {b.ul.map((li, j) => (
          <li key={j}>
            {inline(li.text)}
            {li.children.length > 0 && (
              <ul>
                {li.children.map((c, k) => (
                  <li key={k}>{inline(c.text)}</li>
                ))}
              </ul>
            )}
          </li>
        ))}
      </ul>
    ),
  );
}
