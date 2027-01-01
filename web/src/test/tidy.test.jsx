import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import TidyDialog, { TidyDone } from "../TidyDialog";

const repos = [
  { name: "a", path: "/p/a", branches: ["x", "y"], worktrees: 0 },
  { name: "b", path: "/p/b", branches: ["z"], worktrees: 1 },
];

test("the dialog says what goes from where before anything happens", () => {
  const html = renderToStaticMarkup(<TidyDialog repos={repos} onClose={() => {}} onDone={() => {}} />);
  expect(html).toContain("Removes 3 branches and 1 missing worktree.");
  expect(html).toContain("2 branches");
});

test("what git refused is shown with the reason", () => {
  const html = renderToStaticMarkup(
    <TidyDone
      done={{
        removed: [{ project: "a", branch: "x" }],
        failed: [{ project: "b", what: "z", why: "in use" }],
      }}
    />,
  );
  expect(html).toContain("Removed 1 branch.");
  expect(html).toContain("in use");
});
