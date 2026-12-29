import { el } from './dom.js';
import { MAX_TASK_DEPTH } from '../core/taskTree.js';

/**
 * Render-only recursive hierarchical task tree with 1px structural rails and progress bar.
 */
export function renderTaskTreeView({ tasks = [], taskSummary = { total: 0, completed: 0, percent: 0 }, addingParentId = null }, handlers) {
  let rootInput;

  function renderNodes(nodes, depth) {
    if (!nodes || nodes.length === 0) return null;
    return el(
      'ul',
      { className: depth === 1 ? 'task-tree-list' : 'task-tree-children' },
      nodes.map((node) => {
        const hasChildren = Array.isArray(node.children) && node.children.length > 0;
        let subInput;
        return el(
          'li',
          { dataset: { taskId: node.id } },
          el(
            'div',
            { className: 'task-row' },
            el(
              'div',
              { className: 'task-row-main' },
              el('input', {
                type: 'checkbox',
                checked: Boolean(node.completed),
                'aria-label': `Marcar tarea ${node.title}`,
                onChange: (e) => handlers.onToggleTask?.(node.id, e.target.checked, hasChildren),
              }),
              el(
                'span',
                { className: `task-title ${node.completed ? 'is-completed' : ''}` },
                node.title
              )
            ),
            el(
              'div',
              { style: { display: 'flex', gap: '4px' } },
              depth < MAX_TASK_DEPTH
                ? el(
                    'button',
                    {
                      type: 'button',
                      className: 'btn btn-ghost btn-sm',
                      title: 'Agregar subtarea',
                      onClick: () => handlers.onStartAddSubtask?.(addingParentId === node.id ? null : node.id),
                    },
                    '+ Sub'
                  )
                : null,
              el(
                'button',
                {
                  type: 'button',
                  className: 'btn btn-ghost btn-icon btn-sm',
                  'aria-label': `Eliminar tarea ${node.title}`,
                  onClick: () => handlers.onDeleteTask?.(node),
                },
                '✕'
              )
            )
          ),
          addingParentId === node.id
            ? el(
                'form',
                {
                  className: 'inline-form',
                  style: { paddingLeft: '24px', margin: '4px 0 6px' },
                  onSubmit: (e) => {
                    e.preventDefault();
                    const title = subInput.value.trim();
                    if (!title) return;
                    subInput.value = '';
                    handlers.onCreateTask?.(node.id, title);
                  },
                },
                (subInput = el('input', {
                  type: 'text',
                  className: 'input',
                  style: { flex: '1' },
                  placeholder: 'Título de la subtarea…',
                  required: true,
                })),
                el('button', { type: 'submit', className: 'btn btn-primary btn-sm' }, 'Añadir')
              )
            : null,
          hasChildren ? renderNodes(node.children, depth + 1) : null
        );
      })
    );
  }

  return el(
    'div',
    null,
    taskSummary.total > 0
      ? el(
          'div',
          { style: { marginBottom: '8px' } },
          el(
            'div',
            { style: { display: 'flex', justifyContent: 'space-between', fontSize: '12px' }, className: 'muted tabular-nums' },
            el('span', null, `${taskSummary.completed} de ${taskSummary.total} completadas`),
            el('span', { dataset: { testid: 'task-progress-pct' } }, `${taskSummary.percent}%`)
          ),
          el(
            'div',
            { className: 'progress-track', style: { marginTop: '4px' } },
            el('div', { className: 'progress-fill', style: { width: `${taskSummary.percent}%` } })
          )
        )
      : null,
    el(
      'form',
      {
        className: 'inline-form',
        style: { marginBottom: '8px' },
        onSubmit: (e) => {
          e.preventDefault();
          const title = rootInput.value.trim();
          if (!title) return;
          rootInput.value = '';
          handlers.onCreateTask?.(null, title);
        },
      },
      (rootInput = el('input', {
        type: 'text',
        className: 'input',
        style: { flex: '1' },
        placeholder: '+ Nueva tarea raíz…',
        required: true,
        dataset: { testid: 'new-task-input' },
      })),
      el('button', { type: 'submit', className: 'btn btn-sm', dataset: { testid: 'new-task-submit' } }, 'Añadir')
    ),
    tasks.length === 0
      ? el('p', { className: 'muted', style: { fontSize: '12px' } }, 'Sin tareas en esta tarjeta.')
      : renderNodes(tasks, 1)
  );
}
