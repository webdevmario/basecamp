// Whole-number health score. Rounds down, so 1 issue in 300 items shows 99, never a 100
// next to "1 to review".
export function percent(good, total) {
  return total > 0 ? Math.floor((good / total) * 100) : 100;
}

const normal = new Set([
  "active",
  "current",
  "running",
  "loaded",
  "stopped",
  "unloaded",
  "configured",
  "scheduled",
]);

export function needsReview(item) {
  return !normal.has(item.status);
}

export function assessCategory(cat) {
  const items = cat.items || [];
  const total = items.length;
  const issues = items.filter(needsReview).length;
  return { score: percent(total - issues, total), total, issues };
}

export function globalHealth(categories) {
  const items = categories.flatMap((c) => c.items || []);
  return percent(items.length - items.filter(needsReview).length, items.length);
}

export function matchTerms(query, fields) {
  const haystack = fields.join(" ").toLowerCase();
  return query
    .toLowerCase()
    .trim()
    .split(/\s+/)
    .every((word) => haystack.includes(word));
}

export function filterInventory(categories, query, review, noteFor) {
  return categories
    .map((cat) => ({
      ...cat,
      items: (cat.items || []).filter((item) => {
        if (review && !needsReview(item)) return false;
        if (!query.trim()) return true;
        return matchTerms(query, [
          cat.label,
          item.name,
          item.detail,
          item.systemNote,
          item.status,
          noteFor(cat.id, item.name),
          ...(item.versions || []).flatMap((v) => [v.version, ...(v.globals || [])]),
        ]);
      }),
    }))
    .filter((cat) => cat.items.length);
}

// An empty category can have items: null in older reports.
function validItem(item) {
  return (
    typeof item?.name === "string" &&
    [item.status, item.detail, item.systemNote].every((v) => v == null || typeof v === "string") &&
    (item.versions == null ||
      (Array.isArray(item.versions) &&
        item.versions.every(
          (v) =>
            typeof v?.version === "string" &&
            (v.globals == null ||
              (Array.isArray(v.globals) && v.globals.every((g) => typeof g === "string"))),
        )))
  );
}

export function readScan(data) {
  if (
    typeof data?.meta?.hostname !== "string" ||
    !Array.isArray(data.categories) ||
    !data.categories.length
  ) {
    throw new Error("Invalid scan data");
  }
  for (const cat of data.categories) {
    if (
      typeof cat?.id !== "string" ||
      typeof cat.label !== "string" ||
      (cat.warnings != null &&
        (!Array.isArray(cat.warnings) || !cat.warnings.every((w) => typeof w === "string"))) ||
      (cat.items != null && (!Array.isArray(cat.items) || !cat.items.every(validItem)))
    ) {
      throw new Error("Invalid inventory category");
    }
  }
  return data;
}
