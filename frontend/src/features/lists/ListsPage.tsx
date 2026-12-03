import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router-dom';
import { Copy, ListChecks, Lock, Pin, PinOff, Plus, Trash2, Users } from 'lucide-react';
import api from '../../api';
import { Alert, Badge, Button, Card, EmptyState, IconButton, PageHeader, SectionTitle, Spinner, Tabs } from '../../ui';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import { useAsync } from '../../lib/useAsync';
import { useCan } from '../../store';
import { extractError } from '../../utils/apiError';
import { cn } from '../../lib/cn';
import { ListFormModal } from './ListFormModal';
import { kindIcon } from './utils';
import { LIST_KINDS, type ListKind, type ListTemplate, type TodoList } from './types';

const ListCard = ({ list, canWrite, onPin }: { list: TodoList; canWrite: boolean; onPin: (l: TodoList) => void }) => {
  const { t } = useTranslation('lists');
  const done = list.total_count - list.open_count;
  const pct = list.total_count > 0 ? Math.round((done / list.total_count) * 100) : 0;
  return (
    <Card padded={false} className="flex items-stretch hover:border-violet-300 transition-colors">
      <Link to={`/lists/${list.id}`} className="flex-1 min-w-0 p-4">
        <div className="flex items-center gap-2 text-stone-900 font-medium">
          <span className="text-stone-400 flex-shrink-0">{kindIcon(list.kind)}</span>
          <span className="truncate">{list.title}</span>
          {list.visibility === 'private' && <Lock size={13} className="text-stone-400 flex-shrink-0" aria-label={t('visibility_private')} />}
          {list.visibility === 'parents' && <Users size={13} className="text-stone-400 flex-shrink-0" aria-label={t('visibility_parents')} />}
        </div>
        <div className="mt-2 flex flex-wrap items-center gap-2 text-xs text-stone-500">
          <span>{list.total_count === 0 ? t('no_items') : list.open_count === 0 ? t('all_done') : t('open_of_total', { open: list.open_count, total: list.total_count })}</span>
          {list.person_name && <Badge tone="violet">{list.person_name}</Badge>}
        </div>
        {list.total_count > 0 && (
          <div className="mt-2 h-1.5 rounded-full bg-stone-100 overflow-hidden" aria-hidden>
            <div className={cn('h-full rounded-full', pct === 100 ? 'bg-emerald-500' : 'bg-violet-500')} style={{ width: `${pct}%` }} />
          </div>
        )}
      </Link>
      {canWrite && (
        <div className="flex items-start p-2">
          <IconButton label={list.pinned ? t('unpin') : t('pin')} className="p-2.5" onClick={() => onPin(list)}>
            {list.pinned ? <PinOff size={17} className="text-violet-600" /> : <Pin size={17} />}
          </IconButton>
        </div>
      )}
    </Card>
  );
};

export const ListsPage = () => {
  const { t } = useTranslation('lists');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const canWrite = can('lists.write');
  const navigate = useNavigate();
  const [kind, setKind] = useState<'all' | ListKind>('all');
  const [creating, setCreating] = useState<{ templateId: number | null } | null>(null);
  const [deleteTemplate, setDeleteTemplate] = useState<ListTemplate | null>(null);
  const [error, setError] = useState<string | null>(null);
  const lists = useAsync(() => api.get<TodoList[]>('/lists').then((r) => r.data), []);
  const templates = useAsync(() => api.get<ListTemplate[]>('/list-templates').then((r) => r.data), []);

  const togglePin = async (l: TodoList) => {
    try {
      await api.post(`/lists/${l.id}/pin`, { pinned: !l.pinned });
      await lists.reload();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  const removeTemplate = async () => {
    if (!deleteTemplate) return;
    try {
      await api.delete(`/list-templates/${deleteTemplate.id}`);
      setDeleteTemplate(null);
      await templates.reload();
    } catch (err) {
      setDeleteTemplate(null);
      setError(extractError(err, tc('error')));
    }
  };

  const all = lists.data ?? [];
  const visible = all.filter((l) => kind === 'all' || l.kind === kind);
  const pinned = visible.filter((l) => l.pinned);
  const rest = visible.filter((l) => !l.pinned);
  const byKind = LIST_KINDS.map((k) => ({ kind: k, items: rest.filter((l) => l.kind === k) })).filter((g) => g.items.length > 0);

  return (
    <div className="max-w-4xl space-y-5">
      <PageHeader
        title={t('title')}
        icon={<ListChecks size={20} />}
        subtitle={t('subtitle')}
        actions={
          canWrite && (
            <Button icon={<Plus size={15} />} onClick={() => setCreating({ templateId: null })}>
              {t('new_list')}
            </Button>
          )
        }
      />
      {error && (
        <Alert tone="error" onDismiss={() => setError(null)}>
          {error}
        </Alert>
      )}
      <Tabs
        value={kind}
        onChange={setKind}
        items={[
          { value: 'all' as const, label: t('kinds_all'), count: all.length },
          ...LIST_KINDS.map((k) => ({ value: k, label: t(`kind_plural_${k}`), count: all.filter((l) => l.kind === k).length })),
        ]}
      />
      {lists.loading && !lists.data ? (
        <Spinner />
      ) : lists.error ? (
        <Alert tone="error">{lists.error}</Alert>
      ) : visible.length === 0 ? (
        <EmptyState
          icon={<ListChecks size={32} />}
          title={t('empty_title')}
          action={
            canWrite && (
              <Button icon={<Plus size={15} />} onClick={() => setCreating({ templateId: null })}>
                {t('new_list')}
              </Button>
            )
          }
        >
          {t('empty_hint')}
        </EmptyState>
      ) : (
        <>
          {pinned.length > 0 && (
            <section>
              <SectionTitle>{t('pinned')}</SectionTitle>
              <div className="grid sm:grid-cols-2 gap-3">
                {pinned.map((l) => (
                  <ListCard key={l.id} list={l} canWrite={canWrite} onPin={togglePin} />
                ))}
              </div>
            </section>
          )}
          {byKind.map((g) => (
            <section key={g.kind}>
              <SectionTitle>{t(`kind_plural_${g.kind}`)}</SectionTitle>
              <div className="grid sm:grid-cols-2 gap-3">
                {g.items.map((l) => (
                  <ListCard key={l.id} list={l} canWrite={canWrite} onPin={togglePin} />
                ))}
              </div>
            </section>
          ))}
        </>
      )}

      <section>
        <SectionTitle>{t('templates')}</SectionTitle>
        {(templates.data ?? []).length === 0 ? (
          <p className="text-sm text-stone-500">{t('templates_hint')}</p>
        ) : (
          <Card padded={false}>
            <ul className="divide-y divide-stone-100">
              {(templates.data ?? []).map((tp) => (
                <li key={tp.id} className="flex items-center gap-3 px-4 py-2.5">
                  <span className="text-stone-400">{kindIcon(tp.kind)}</span>
                  <div className="flex-1 min-w-0">
                    <div className="text-sm font-medium text-stone-800 truncate">{tp.title}</div>
                    <div className="text-xs text-stone-500">{t('template_items', { count: tp.item_count })}</div>
                  </div>
                  {canWrite && (
                    <>
                      <Button size="sm" variant="secondary" icon={<Copy size={13} />} onClick={() => setCreating({ templateId: tp.id })}>
                        {t('use_template')}
                      </Button>
                      <IconButton label={t('delete_template')} className="p-2" onClick={() => setDeleteTemplate(tp)}>
                        <Trash2 size={15} />
                      </IconButton>
                    </>
                  )}
                </li>
              ))}
            </ul>
          </Card>
        )}
      </section>

      {creating && (
        <ListFormModal
          open
          onClose={() => setCreating(null)}
          templates={templates.data ?? []}
          initialTemplateId={creating.templateId}
          onSaved={(l) => {
            setCreating(null);
            navigate(`/lists/${l.id}`);
          }}
        />
      )}
      <ConfirmDialog open={!!deleteTemplate} title={t('delete_template')} body={deleteTemplate?.title} onCancel={() => setDeleteTemplate(null)} onConfirm={removeTemplate} />
    </div>
  );
};
