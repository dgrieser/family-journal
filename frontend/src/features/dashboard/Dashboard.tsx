import { useMemo, useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { ArrowLeftRight, BookOpen, CalendarDays, ChevronRight, ListChecks, MessagesSquare, Phone, School, Settings2 } from 'lucide-react';
import api from '../../api';
import { useAuthStore, useCan } from '../../store';
import type { PaginatedResponse, Post } from '../../types';
import { userName } from '../../types';
import { Badge, Card, Checkbox, Modal } from '../../ui';
import { useAsync } from '../../lib/useAsync';
import { formatDateTime, formatDayShort, formatRelative, formatTime, todayISO } from '../../lib/format';

type TileId = 'events' | 'campaigns' | 'timetable' | 'todos' | 'handover' | 'discussions' | 'journal';
const ALL_TILES: TileId[] = ['campaigns', 'events', 'timetable', 'todos', 'handover', 'discussions', 'journal'];

const HIDDEN_KEY = 'fj_dashboard_hidden';
const readHidden = (key: string): TileId[] => {
  try {
    return JSON.parse(localStorage.getItem(key) || '[]') as TileId[];
  } catch {
    return [];
  }
};

/** Swallows errors of single tiles (feature disabled or no permission) so the dashboard still renders. */
const optional = async <T,>(p: Promise<{ data: T }>): Promise<T | null> => {
  try {
    return (await p).data;
  } catch {
    return null;
  }
};

const Tile = ({ title, icon, to, children, count }: { title: ReactNode; icon: ReactNode; to: string; children: ReactNode; count?: number }) => (
  <Card padded={false} className="flex flex-col">
    <Link to={to} className="flex items-center justify-between px-4 py-3 border-b border-stone-100 hover:bg-stone-50 rounded-t-lg">
      <span className="flex items-center gap-2 text-sm font-semibold text-stone-800">
        <span className="text-violet-600">{icon}</span>
        {title}
        {count !== undefined && count > 0 && <Badge tone="violet">{count}</Badge>}
      </span>
      <ChevronRight size={16} className="text-stone-400" />
    </Link>
    <div className="px-4 py-3 flex-1">{children}</div>
  </Card>
);

const Empty = ({ children }: { children: ReactNode }) => <p className="text-sm text-stone-400 py-2">{children}</p>;

interface EventOccurrence {
  id: number;
  title: string;
  start: string;
  end: string;
  all_day: boolean;
  source?: string;
}
interface Confirmation {
  event_id: number;
  title: string;
  start: string;
}
interface QueueItem {
  entry_id: number;
  campaign_id: number;
  campaign_title?: string;
  contact: { name: string; specialty?: string | null };
  reachable_now: boolean | null;
  due: boolean;
  next_action_at?: string | null;
}
interface TodayTimetable {
  child: { id: number; name: string };
  lessons: { starts: string; ends: string; subject: string; room?: string | null; period?: number }[];
}
interface ListsSummary {
  pinned: { id: number; title: string; kind: string; open_count: number }[];
  my_todos: { item_id: number; list_id: number; list_title: string; text: string; due_at: string | null }[];
}
interface NextHandover {
  id: number;
  scheduled_at: string;
  location?: string | null;
  person_name?: string | null;
  from_name?: string | null;
  to_name?: string | null;
  open_items?: number;
}
interface DiscussionSummary {
  id: number;
  title: string;
  unread: number;
}

const asArray = <T,>(v: unknown, key?: string): T[] => {
  if (Array.isArray(v)) return v as T[];
  if (key && v && typeof v === 'object' && Array.isArray((v as Record<string, unknown>)[key])) return (v as Record<string, T[]>)[key];
  return [];
};

/** Hidden tiles are stored per user; the dashboard remounts for another user or family. */
export const Dashboard = () => {
  const userId = useAuthStore((s) => s.user?.id);
  const familyId = useAuthStore((s) => s.user?.family?.id);
  return userId == null ? null : <UserDashboard key={`${userId}_${familyId ?? ''}`} storageKey={`${HIDDEN_KEY}_${userId}`} />;
};

const UserDashboard = ({ storageKey }: { storageKey: string }) => {
  const { t } = useTranslation('dashboard');
  const user = useAuthStore((s) => s.user);
  const can = useCan();
  const [hidden, setHidden] = useState<TileId[]>(() => readHidden(storageKey));
  const [customize, setCustomize] = useState(false);

  // Date-only bounds are read in the family timezone by the API.
  const range = useMemo(() => {
    const from = todayISO();
    const to = new Date(`${from}T00:00:00Z`);
    to.setUTCDate(to.getUTCDate() + 8);
    return { from, to: to.toISOString().slice(0, 10) };
  }, []);

  const data = useAsync(async () => {
    const [events, confirmations, queue, timetable, lists, handover, discussions, posts] = await Promise.all([
      can('calendar.read') ? optional(api.get('/events', { params: range })) : null,
      can('calendar.read') ? optional(api.get('/events/confirmations/pending')) : null,
      can('campaigns.read') ? optional(api.get('/campaigns/queue')) : null,
      optional(api.get('/timetables/today')),
      can('lists.read') ? optional(api.get('/lists/summary')) : null,
      optional(api.get('/handovers/next')),
      optional(api.get('/discussions/summary')),
      can('journal.read') ? optional(api.get<PaginatedResponse<Post>>('/posts', { params: { page: 1, pageSize: 4 } })) : null,
    ]);
    return { events, confirmations, queue, timetable, lists, handover, discussions, posts };
  }, [range]);

  const toggle = (id: TileId, show: boolean) => {
    const next = show ? hidden.filter((h) => h !== id) : [...hidden, id];
    setHidden(next);
    try {
      localStorage.setItem(storageKey, JSON.stringify(next));
    } catch {
      /* ignore */
    }
  };

  const d = data.data;
  const events = asArray<EventOccurrence>(d?.events, 'items').slice(0, 8);
  const confirmations = asArray<Confirmation>(d?.confirmations, 'items');
  const fullQueue = asArray<QueueItem>(d?.queue, 'items');
  const queue = fullQueue.slice(0, 6);
  const timetable = asArray<TodayTimetable>(d?.timetable);
  const lists = (d?.lists as ListsSummary | null) ?? null;
  const handover = ((d?.handover as { handover?: NextHandover | null } | null)?.handover) ?? null;
  const discussions = asArray<DiscussionSummary>(d?.discussions, 'items');
  const posts = (d?.posts as PaginatedResponse<Post> | null)?.items ?? [];
  const greetingName = user?.display_name || user?.email?.split('@')[0] || '';

  const tiles: Record<TileId, ReactNode> = {
    campaigns: d?.queue != null && (
      <Tile title={t('campaigns')} icon={<Phone size={16} />} to="/campaigns" count={fullQueue.filter((q) => q.due || q.reachable_now).length}>
        {queue.length === 0 ? (
          <Empty>{t('campaigns_empty')}</Empty>
        ) : (
          <ul className="space-y-2">
            {queue.map((q) => (
              <li key={q.entry_id}>
                <Link to={`/campaigns/${q.campaign_id}`} className="flex items-center justify-between gap-2 text-sm hover:text-violet-700">
                  <span className="min-w-0">
                    <span className="font-medium text-stone-800 block truncate">{q.contact?.name}</span>
                    <span className="text-xs text-stone-500 block truncate">{q.campaign_title}</span>
                  </span>
                  {q.due ? <Badge tone="amber">{t('due')}</Badge> : q.reachable_now ? <Badge tone="green">{t('reachable_now')}</Badge> : null}
                </Link>
              </li>
            ))}
          </ul>
        )}
      </Tile>
    ),
    events: d?.events != null && (
      <Tile title={t('events')} icon={<CalendarDays size={16} />} to="/calendar" count={confirmations.length}>
        {confirmations.length > 0 && (
          <div className="mb-3 rounded-md bg-amber-50 border border-amber-200 px-3 py-2 text-sm text-amber-800">
            {t('confirmations_pending', { count: confirmations.length })}
          </div>
        )}
        {events.length === 0 ? (
          <Empty>{t('events_empty')}</Empty>
        ) : (
          <ul className="space-y-1.5">
            {events.map((e, i) => (
              <li key={`${e.id}-${e.start}-${i}`} className="flex gap-3 text-sm">
                <span className="w-24 flex-shrink-0 text-stone-500 tabular-nums">
                  {formatDayShort(e.start)}
                  {!e.all_day && <span className="block text-xs">{formatTime(e.start)}</span>}
                </span>
                <span className="text-stone-800 min-w-0 truncate">{e.title}</span>
              </li>
            ))}
          </ul>
        )}
      </Tile>
    ),
    timetable: d?.timetable != null && (
      <Tile title={t('timetable')} icon={<School size={16} />} to="/timetable">
        {timetable.every((c) => c.lessons.length === 0) ? (
          <Empty>{t('timetable_empty')}</Empty>
        ) : (
          <div className="space-y-3">
            {timetable
              .filter((c) => c.lessons.length > 0)
              .map((c) => (
                <div key={c.child.id}>
                  <div className="text-xs font-semibold text-stone-500 mb-1">{c.child.name}</div>
                  <ul className="space-y-0.5">
                    {c.lessons.map((l, i) => (
                      <li key={i} className="flex gap-3 text-sm">
                        <span className="w-24 text-stone-500 tabular-nums">
                          {l.starts}–{l.ends}
                        </span>
                        <span className="text-stone-800 truncate">
                          {l.subject}
                          {l.room && <span className="text-stone-400"> · {l.room}</span>}
                        </span>
                      </li>
                    ))}
                  </ul>
                </div>
              ))}
          </div>
        )}
      </Tile>
    ),
    todos: lists != null && (
      <Tile title={t('todos')} icon={<ListChecks size={16} />} to="/lists" count={lists.my_todos?.length}>
        {(lists.my_todos ?? []).length === 0 && (lists.pinned ?? []).length === 0 ? (
          <Empty>{t('todos_empty')}</Empty>
        ) : (
          <div className="space-y-3">
            {(lists.my_todos ?? []).length > 0 && (
              <ul className="space-y-1">
                {lists.my_todos.slice(0, 5).map((todo) => (
                  <li key={todo.item_id}>
                    <Link to={`/lists/${todo.list_id}`} className="flex justify-between gap-2 text-sm hover:text-violet-700">
                      <span className="truncate text-stone-800">{todo.text}</span>
                      {todo.due_at && <span className="text-xs text-stone-500 flex-shrink-0">{formatRelative(todo.due_at)}</span>}
                    </Link>
                  </li>
                ))}
              </ul>
            )}
            {(lists.pinned ?? []).length > 0 && (
              <div className="flex flex-wrap gap-2">
                {lists.pinned.map((l) => (
                  <Link key={l.id} to={`/lists/${l.id}`} className="text-xs rounded-full border border-stone-200 px-2.5 py-1 hover:border-violet-300 hover:text-violet-700">
                    {l.title} <span className="text-stone-400">{l.open_count}</span>
                  </Link>
                ))}
              </div>
            )}
          </div>
        )}
      </Tile>
    ),
    handover: handover?.id ? (
      <Tile title={t('handover')} icon={<ArrowLeftRight size={16} />} to={`/handovers/${handover.id}`}>
        <div className="text-sm">
          <div className="font-medium text-stone-800">{formatDateTime(handover.scheduled_at)}</div>
          <div className="text-stone-500">
            {handover.person_name}
            {handover.from_name && handover.to_name && <> · {handover.from_name} → {handover.to_name}</>}
            {handover.location && <> · {handover.location}</>}
          </div>
          {!!handover.open_items && <div className="mt-2 text-xs text-amber-700">{t('open_items', { count: handover.open_items })}</div>}
        </div>
      </Tile>
    ) : null,
    discussions: discussions.length > 0 && (
      <Tile title={t('discussions')} icon={<MessagesSquare size={16} />} to="/discussions" count={(d?.discussions as { unread_total?: number } | null)?.unread_total ?? discussions.reduce((n, x) => n + (x.unread || 0), 0)}>
        <ul className="space-y-1.5">
          {discussions.slice(0, 5).map((x) => (
            <li key={x.id}>
              <Link to={`/discussions/${x.id}`} className="flex justify-between gap-2 text-sm hover:text-violet-700">
                <span className="truncate text-stone-800">{x.title}</span>
                {x.unread > 0 && <Badge tone="violet">{x.unread}</Badge>}
              </Link>
            </li>
          ))}
        </ul>
      </Tile>
    ),
    journal: d?.posts != null && (
      <Tile title={t('journal')} icon={<BookOpen size={16} />} to="/journal">
        {posts.length === 0 ? (
          <Empty>{t('journal_empty')}</Empty>
        ) : (
          <ul className="space-y-2">
            {posts.map((p) => (
              <li key={p.id} className="text-sm">
                <div className="text-xs text-stone-500">
                  {formatRelative(p.created_at)} · {userName(p.user)}
                </div>
                <div className="text-stone-800 line-clamp-2">{p.text}</div>
              </li>
            ))}
          </ul>
        )}
      </Tile>
    ),
  };

  return (
    <div className="max-w-6xl">
      <div className="flex items-start justify-between gap-3 mb-5">
        <div>
          <h1 className="text-xl font-semibold text-stone-900">{t('greeting', { name: greetingName })}</h1>
          <p className="text-sm text-stone-500 mt-0.5">{user?.family?.name}</p>
        </div>
        <button type="button" onClick={() => setCustomize(true)} className="p-2 rounded-md text-stone-400 hover:text-stone-700 hover:bg-stone-100" aria-label={t('customize')}>
          <Settings2 size={18} />
        </button>
      </div>
      {data.loading && !d ? (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {[0, 1, 2].map((i) => (
            <div key={i} className="h-40 rounded-lg bg-stone-100 animate-pulse" />
          ))}
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3 items-start">
          {ALL_TILES.filter((id) => !hidden.includes(id)).map((id) => (tiles[id] ? <div key={id}>{tiles[id]}</div> : null))}
        </div>
      )}
      <Modal open={customize} onClose={() => setCustomize(false)} title={t('customize')} size="sm">
        <div className="space-y-2.5">
          {ALL_TILES.map((id) => (
            <Checkbox key={id} label={t(id)} checked={!hidden.includes(id)} onChange={(e) => toggle(id, e.target.checked)} />
          ))}
        </div>
      </Modal>
    </div>
  );
};
