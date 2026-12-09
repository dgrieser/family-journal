import { useEffect, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { ArrowDown, ArrowLeft, ArrowUp, Bell, Check, ChevronDown, ChevronRight, GripVertical, Lock, Pencil, Plus, RotateCcw, Save, Settings, Share2, Trash2, User, Users } from 'lucide-react';
import api from '../../api';
import { Alert, Badge, Button, Card, EmptyState, Field, IconButton, Input, Modal, PageHeader, Spinner } from '../../ui';
import { ConfirmDialog } from '../../components/ConfirmDialog';
import { ShareLinksDialog } from '../../components/ShareLinksDialog';
import { useAsync } from '../../lib/useAsync';
import { formatDateTime } from '../../lib/format';
import { cn } from '../../lib/cn';
import { useCan } from '../../store';
import { userName } from '../../types';
import { extractError } from '../../utils/apiError';
import { ItemEditModal } from './ItemEditModal';
import { ListFormModal } from './ListFormModal';
import { Linkify } from './Linkify';
import { useMembers } from './useMembers';
import { isPast, kindIcon } from './utils';
import type { ListItem, TodoList } from './types';

const POLL_MS = 15_000;

interface ListResponse {
  list: TodoList;
  items: ListItem[];
}

export const ListDetailPage = () => {
  const { id = '' } = useParams();
  const { t } = useTranslation('lists');
  const { t: tc } = useTranslation('common');
  const navigate = useNavigate();
  const can = useCan();
  const canWrite = can('lists.write');
  const members = useMembers();
  const memberName = (uid: number | null) => {
    const m = members.find((x) => x.user_id === uid);
    return m ? userName(m) : null;
  };
  const data = useAsync(() => api.get<ListResponse>(`/lists/${id}`).then((r) => r.data), [id]);
  const { reload, setData } = data;
  const [text, setText] = useState('');
  const [quantity, setQuantity] = useState('');
  const [adding, setAdding] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState<ListItem | null>(null);
  const [deleteItem, setDeleteItem] = useState<ListItem | null>(null);
  const [showDone, setShowDone] = useState(true);
  const [confirm, setConfirm] = useState<'uncheck' | 'delete' | null>(null);
  const [templateTitle, setTemplateTitle] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);
  const [shareOpen, setShareOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [dragId, setDragId] = useState<number | null>(null);

  // Keep the list fresh while it is open: every 15 s and when the window gets focus.
  useEffect(() => {
    const refresh = () => {
      if (document.visibilityState === 'visible') void reload();
    };
    const timer = window.setInterval(refresh, POLL_MS);
    window.addEventListener('focus', refresh);
    document.addEventListener('visibilitychange', refresh);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener('focus', refresh);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [reload]);

  const run = async (fn: () => Promise<unknown>) => {
    setError(null);
    try {
      await fn();
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
    await reload();
  };

  if (data.loading && !data.data) return <Spinner />;
  if (!data.data) return <Alert tone="error">{data.error}</Alert>;
  const { list, items } = data.data;
  const open = items.filter((i) => !i.done);
  const done = items.filter((i) => i.done);

  const add = async (e: FormEvent) => {
    e.preventDefault();
    if (!text.trim()) return;
    setAdding(true);
    await run(async () => {
      await api.post(`/lists/${list.id}/items`, { text, quantity });
      setText('');
      setQuantity('');
    });
    setAdding(false);
    document.getElementById('list-quick-add')?.focus();
  };

  const toggle = (item: ListItem) => {
    if (!canWrite) return;
    setData({ list, items: items.map((i) => (i.id === item.id ? { ...i, done: !i.done } : i)) });
    void run(() => api.post(`/lists/${list.id}/items/${item.id}/done`, { done: !item.done }));
  };

  const saveOrder = (orderedOpen: ListItem[]) => {
    const ordered = [...orderedOpen, ...done];
    setData({ list, items: ordered });
    void run(() => api.put(`/lists/${list.id}/order`, { item_ids: ordered.map((i) => i.id) }));
  };

  const move = (index: number, delta: number) => {
    const target = index + delta;
    if (target < 0 || target >= open.length) return;
    const next = [...open];
    [next[index], next[target]] = [next[target], next[index]];
    saveOrder(next);
  };

  const dropOn = (targetId: number) => {
    if (dragId == null || dragId === targetId) return;
    const next = open.filter((i) => i.id !== dragId);
    const dragged = open.find((i) => i.id === dragId);
    const at = next.findIndex((i) => i.id === targetId);
    if (!dragged || at < 0) return;
    next.splice(at, 0, dragged);
    setDragId(null);
    saveOrder(next);
  };

  const removeItem = async () => {
    if (!deleteItem) return;
    const target = deleteItem;
    setDeleteItem(null);
    setEditing(null);
    await run(() => api.delete(`/lists/${list.id}/items/${target.id}`));
  };

  const saveTemplate = async (e: FormEvent) => {
    e.preventDefault();
    const title = templateTitle;
    setTemplateTitle(null);
    await run(async () => {
      await api.post(`/lists/${list.id}/save-template`, { title });
      setInfo(t('template_saved'));
    });
  };

  const deleteList = async () => {
    setConfirm(null);
    try {
      await api.delete(`/lists/${list.id}`);
      navigate('/lists');
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  const renderItem = (item: ListItem, index: number) => {
    const assignee = memberName(item.assignee_user_id);
    const overdue = !item.done && isPast(item.due_at);
    return (
      <li
        key={item.id}
        draggable={canWrite && !item.done}
        onDragStart={() => setDragId(item.id)}
        onDragOver={(e) => {
          if (dragId != null && !item.done) e.preventDefault();
        }}
        onDrop={() => dropOn(item.id)}
        onDragEnd={() => setDragId(null)}
        className={cn('flex items-start gap-2 px-2 sm:px-3 py-1.5', dragId === item.id && 'opacity-50')}
      >
        {canWrite && !item.done && <GripVertical size={16} className="hidden md:block mt-3 text-stone-300 cursor-grab flex-shrink-0" aria-hidden />}
        <button
          type="button"
          onClick={() => toggle(item)}
          disabled={!canWrite}
          aria-pressed={item.done}
          aria-label={item.done ? t('mark_open') : t('mark_done')}
          className={cn(
            'mt-1 flex-shrink-0 w-9 h-9 rounded-full border-2 flex items-center justify-center transition-colors',
            item.done ? 'bg-emerald-500 border-emerald-500 text-white' : 'border-stone-300 text-transparent hover:border-violet-400',
          )}
        >
          <Check size={18} />
        </button>
        <div className="flex-1 min-w-0 py-2 cursor-pointer" onClick={() => toggle(item)}>
          <div className={cn('text-sm break-words', item.done ? 'line-through text-stone-400' : 'text-stone-800')}>
            {item.quantity && <span className="font-semibold mr-1.5">{item.quantity}</span>}
            <Linkify text={item.text} />
          </div>
          {(assignee || item.due_at || item.remind_at) && (
            <div className="mt-1 flex flex-wrap gap-1.5">
              {assignee && (
                <Badge tone="violet">
                  <User size={11} /> {assignee}
                </Badge>
              )}
              {item.due_at && <Badge tone={overdue ? 'red' : 'stone'}>{t('due_at', { date: formatDateTime(item.due_at) })}</Badge>}
              {item.remind_at && !item.done && (
                <Badge tone="sky">
                  <Bell size={11} /> {formatDateTime(item.remind_at)}
                </Badge>
              )}
            </div>
          )}
        </div>
        {canWrite && (
          <div className="flex items-center flex-shrink-0 mt-1">
            {!item.done && (
              <>
                <IconButton label={t('move_up')} className="p-2" disabled={index === 0} onClick={() => move(index, -1)}>
                  <ArrowUp size={16} />
                </IconButton>
                <IconButton label={t('move_down')} className="p-2" disabled={index === open.length - 1} onClick={() => move(index, 1)}>
                  <ArrowDown size={16} />
                </IconButton>
              </>
            )}
            <IconButton label={t('edit_item')} className="p-2" onClick={() => setEditing(item)}>
              <Pencil size={16} />
            </IconButton>
          </div>
        )}
      </li>
    );
  };

  return (
    <div className="max-w-3xl space-y-4">
      <Link to="/lists" className="inline-flex items-center gap-1 text-sm text-stone-500 hover:text-stone-800">
        <ArrowLeft size={15} /> {t('title')}
      </Link>
      <PageHeader
        title={list.title}
        icon={kindIcon(list.kind, 20)}
        subtitle={
          <span className="inline-flex flex-wrap items-center gap-2">
            <span>{t(`kind_${list.kind}`)}</span>
            {list.visibility !== 'family' && (
              <Badge tone="stone">
                {list.visibility === 'private' ? <Lock size={11} /> : <Users size={11} />} {t(`visibility_${list.visibility}`)}
              </Badge>
            )}
            {list.person_name && <Badge tone="violet">{list.person_name}</Badge>}
            <span>{t('open_of_total', { open: list.open_count, total: list.total_count })}</span>
          </span>
        }
        actions={
          canWrite && (
            <>
              {can('share.manage') && list.visibility !== 'private' && (
                <Button variant="secondary" size="sm" icon={<Share2 size={14} />} onClick={() => setShareOpen(true)}>
                  {tc('share')}
                </Button>
              )}
              <Button variant="secondary" size="sm" icon={<RotateCcw size={14} />} disabled={done.length === 0} onClick={() => setConfirm('uncheck')}>
                {t('uncheck_all')}
              </Button>
              <Button variant="secondary" size="sm" icon={<Save size={14} />} disabled={items.length === 0} onClick={() => setTemplateTitle(list.title)}>
                {t('save_template')}
              </Button>
              <Button variant="secondary" size="sm" icon={<Settings size={14} />} onClick={() => setSettingsOpen(true)}>
                {t('edit_list')}
              </Button>
              <Button variant="ghost" size="sm" icon={<Trash2 size={14} />} onClick={() => setConfirm('delete')}>
                {tc('delete')}
              </Button>
            </>
          )
        }
      />
      {error && (
        <Alert tone="error" onDismiss={() => setError(null)}>
          {error}
        </Alert>
      )}
      {info && (
        <Alert tone="success" onDismiss={() => setInfo(null)}>
          {info}
        </Alert>
      )}

      {canWrite && (
        <form onSubmit={add} className="flex gap-2">
          <Input id="list-quick-add" value={text} onChange={(e) => setText(e.target.value)} placeholder={t('add_placeholder')} maxLength={1000} className="flex-1 py-2.5" aria-label={t('add_placeholder')} />
          <Input value={quantity} onChange={(e) => setQuantity(e.target.value)} placeholder={t('quantity')} maxLength={40} className="w-20 sm:w-28 py-2.5" aria-label={t('quantity')} />
          <Button type="submit" icon={<Plus size={16} />} loading={adding} disabled={!text.trim()} className="py-2.5">
            <span className="hidden sm:inline">{tc('add')}</span>
          </Button>
        </form>
      )}

      {items.length === 0 ? (
        <EmptyState icon={kindIcon(list.kind, 32)} title={t('no_items')}>
          {canWrite ? t('no_items_hint') : null}
        </EmptyState>
      ) : (
        <>
          {open.length > 0 ? (
            <Card padded={false}>
              <ul className="divide-y divide-stone-100">{open.map((item, i) => renderItem(item, i))}</ul>
            </Card>
          ) : (
            <Alert tone="success">{t('all_done')}</Alert>
          )}
          {canWrite && open.length > 1 && <p className="hidden md:block text-xs text-stone-400">{t('drag_hint')}</p>}
          {done.length > 0 && (
            <div>
              <button type="button" onClick={() => setShowDone(!showDone)} className="flex items-center gap-1 py-2 text-sm font-medium text-stone-500 hover:text-stone-800">
                {showDone ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
                {t('done_section', { count: done.length })}
              </button>
              {showDone && (
                <Card padded={false}>
                  <ul className="divide-y divide-stone-100">{done.map((item, i) => renderItem(item, i))}</ul>
                </Card>
              )}
            </div>
          )}
        </>
      )}

      {editing && (
        <ItemEditModal
          list={list}
          item={editing}
          members={members}
          onClose={() => setEditing(null)}
          onDelete={setDeleteItem}
          onSaved={() => {
            setEditing(null);
            void reload();
          }}
        />
      )}
      {settingsOpen && (
        <ListFormModal
          open
          list={list}
          onClose={() => setSettingsOpen(false)}
          onSaved={() => {
            setSettingsOpen(false);
            void reload();
          }}
        />
      )}
      <Modal
        open={templateTitle !== null}
        onClose={() => setTemplateTitle(null)}
        title={t('save_template')}
        size="sm"
        footer={
          <>
            <Button variant="secondary" onClick={() => setTemplateTitle(null)}>
              {tc('cancel')}
            </Button>
            <Button type="submit" form="template-form">
              {tc('save')}
            </Button>
          </>
        }
      >
        <form id="template-form" onSubmit={saveTemplate} className="space-y-3">
          <p className="text-sm text-stone-500">{t('save_template_hint')}</p>
          {/* Templates are shared with the whole family, also those saved from a private list. */}
          <p className="text-sm font-medium">
            {t('visibility_label')}: {t('visibility_family')}
          </p>
          <Field label={t('template_title')}>
            <Input value={templateTitle ?? ''} onChange={(e) => setTemplateTitle(e.target.value)} required maxLength={255} />
          </Field>
        </form>
      </Modal>
      <ShareLinksDialog open={shareOpen} onClose={() => setShareOpen(false)} targetType="list" targetId={list.id} allowCheck={list.kind === 'wishlist'} />
      <ConfirmDialog open={!!deleteItem} title={t('delete_item')} body={deleteItem?.text} onCancel={() => setDeleteItem(null)} onConfirm={removeItem} />
      <ConfirmDialog
        open={confirm === 'uncheck'}
        title={t('uncheck_all')}
        body={t('uncheck_all_body')}
        confirmLabel={t('uncheck_all')}
        onCancel={() => setConfirm(null)}
        onConfirm={() => {
          setConfirm(null);
          void run(() => api.post(`/lists/${list.id}/uncheck-all`));
        }}
      />
      <ConfirmDialog open={confirm === 'delete'} title={t('delete_list')} body={t('delete_list_body')} onCancel={() => setConfirm(null)} onConfirm={deleteList} />
    </div>
  );
};
