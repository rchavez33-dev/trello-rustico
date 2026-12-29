/**
 * Multi-criteria filter state and query string builder (DOM-free).
 */
export function createEmptyFilters() {
  return {
    q: '',
    color: '',
    column_id: '',
    emoji: '',
    has_images: '',
    has_links: '',
    task_status: '',
    has_relations: '',
    relation_type: '',
  };
}

export function buildFilterQueryString(filters = {}) {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(filters)) {
    const v = String(value ?? '').trim();
    if (v !== '') {
      params.set(key, v);
    }
  }
  return params.toString();
}

export function countActiveFilters(filters = {}) {
  let count = 0;
  for (const value of Object.values(filters)) {
    if (String(value ?? '').trim() !== '') {
      count += 1;
    }
  }
  return count;
}

export function hasActiveFilters(filters = {}) {
  return countActiveFilters(filters) > 0;
}
