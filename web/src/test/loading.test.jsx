import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import BoardView from "../BoardView";
import ChangesView from "../ChangesView";
import ClaudeView from "../ClaudeView";
import ConfigsView from "../ConfigsView";
import DevicesView from "../DevicesView";
import JobsView from "../JobsView";
import { PhoneAlertsBody } from "../PhoneAlerts";
import ProjectsView from "../ProjectsView";

const report = (error, loading) => ({ data: null, error, loading, reload() {}, group: "waiting" });
const PAGES = {
  Board: (r) => <BoardView board={r} />,
  Changes: (r) => <ChangesView changes={r} />,
  Claude: (r) => <ClaudeView claude={r} />,
  Configs: (r) => <ConfigsView configs={r} />,
  Devices: (r) => <DevicesView devices={r} />,
  Jobs: (r) => <JobsView jobs={r} />,
  "Phone alerts": (r) => <PhoneAlertsBody report={r} step="ready" here={null} />,
  Projects: (r) => <ProjectsView projects={r} notes={{}} />,
};

test.each(Object.entries(PAGES))("%s has its title and a line under it before its report", (title, page) => {
  const html = renderToStaticMarkup(page(report(null, true)));
  expect(html).toContain(`<h1 class="page-title">${title}</h1><div class="page-sub">`);
  expect(html).not.toMatch(/\b0\b[^"<]*</); // no count that is only zero because nothing has loaded
});

test.each(Object.entries(PAGES))("%s keeps saying what failed while it tries again", (_, page) => {
  const html = renderToStaticMarkup(page(report("basecamp API answered 500", true)));
  expect(html).toContain("basecamp API answered 500");
  expect(html).not.toContain("skeleton");
});
