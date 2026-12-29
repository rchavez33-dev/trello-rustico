/**
 * Pure recursive task tree helpers (DOM-free).
 */
export const MAX_TASK_DEPTH = 10;

export function computeTaskSummary(nodes = []) {
  let total = 0;
  let completed = 0;

  function walk(items) {
    if (!Array.isArray(items)) return;
    for (const n of items) {
      if (!n) continue;
      total += 1;
      if (n.completed) completed += 1;
      if (Array.isArray(n.children) && n.children.length > 0) {
        walk(n.children);
      }
    }
  }

  walk(nodes);
  const percent = total > 0 ? Math.round((completed * 100) / total) : 0;
  return { total, completed, percent };
}

export function findTaskById(nodes = [], id) {
  if (!Array.isArray(nodes) || !id) return null;
  for (const n of nodes) {
    if (!n) continue;
    if (n.id === id) return n;
    const found = findTaskById(n.children, id);
    if (found) return found;
  }
  return null;
}

export function flattenTasks(nodes = [], depth = 1, acc = []) {
  if (!Array.isArray(nodes)) return acc;
  for (const n of nodes) {
    if (!n) continue;
    acc.push({ node: n, depth });
    if (Array.isArray(n.children) && n.children.length > 0) {
      flattenTasks(n.children, depth + 1, acc);
    }
  }
  return acc;
}
