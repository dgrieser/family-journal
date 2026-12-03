import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { CheckCircle2, MessagesSquare, Plus, Users } from 'lucide-react';
import api from '../../api';
import { useCan } from '../../store';
import { userName } from '../../types';
import { Alert, Badge, Button, Card, EmptyState, PageHeader, Spinner, Tabs } from '../../ui';
import { useAsync } from '../../lib/useAsync';
import { formatRelative } from '../../lib/format';
import { TOPICS, topicTone, type Discussion, type DiscussionStatus, type Topic } from './types';
import { TopicChips } from './TopicChips';
import { NewDiscussionModal } from './NewDiscussionModal';

export const DiscussionsPage = () => {
  const { t } = useTranslation('discussions');
  const { t: tc } = useTranslation('common');
  const can = useCan();
  const [status, setStatus] = useState<DiscussionStatus>('open');
  const [topic, setTopic] = useState<Topic | null>(null);
  const [creating, setCreating] = useState(false);
  const allowed = can('discussions.join') || can('discussions.all');
  const data = useAsync(() => (allowed ? api.get<Discussion[]>('/discussions').then((r) => r.data) : Promise.resolve([])), [allowed]);

  if (!allowed) {
    return (
      <div className="max-w-3xl">
        <PageHeader title={t('title')} icon={<MessagesSquare size={20} />} />
        <Alert tone="info">{tc('no_permission')}</Alert>
      </div>
    );
  }

  const all = data.data ?? [];
  const counts = { open: all.filter((d) => d.status === 'open').length, closed: all.filter((d) => d.status === 'closed').length };
  const items = all.filter((d) => d.status === status && (!topic || d.topic === topic));
  const unread = all.filter((d) => d.status === 'open').reduce((n, d) => n + d.unread, 0);

  return (
    <div className="max-w-3xl">
      <PageHeader
        title={t('title')}
        icon={<MessagesSquare size={20} />}
        subtitle={t('subtitle')}
        actions={
          <Button icon={<Plus size={16} />} onClick={() => setCreating(true)} className="min-h-10">
            {t('new')}
          </Button>
        }
      />
      {data.error && <Alert tone="error">{data.error}</Alert>}
      <Tabs
        value={status}
        onChange={setStatus}
        items={[
          { value: 'open', label: unread > 0 ? `${t('tab_open')} · ${t('unread_count', { count: unread })}` : t('tab_open'), count: counts.open },
          { value: 'closed', label: t('tab_closed'), count: counts.closed },
        ]}
      />
      <div className="mb-4 -mx-1 px-1 overflow-x-auto">
        <TopicChips value={topic} onChange={setTopic} topics={TOPICS} allowAll />
      </div>
      {data.loading && !data.data ? (
        <Spinner />
      ) : items.length === 0 ? (
        <EmptyState
          icon={<MessagesSquare size={32} />}
          title={status === 'open' ? t('empty_open') : t('empty_closed')}
          action={
            status === 'open' && (
              <Button icon={<Plus size={16} />} onClick={() => setCreating(true)}>
                {t('new')}
              </Button>
            )
          }
        >
          {status === 'open' ? t('empty_open_hint') : t('empty_closed_hint')}
        </EmptyState>
      ) : (
        <ul className="space-y-2">
          {items.map((d) => (
            <li key={d.id}>
              <Link to={`/discussions/${d.id}`} className="block focus:outline-none focus-visible:ring-2 focus-visible:ring-violet-500 rounded-lg">
                <Card className="hover:border-violet-300 transition-colors">
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        {d.status === 'closed' && <CheckCircle2 size={15} className="text-emerald-600 flex-shrink-0" />}
                        <h2 className={d.unread > 0 ? 'font-semibold text-stone-900 truncate' : 'font-medium text-stone-800 truncate'}>{d.title}</h2>
                      </div>
                      <div className="flex flex-wrap items-center gap-1.5 mt-1.5">
                        <Badge tone={topicTone(d.topic)}>{t(`topic_${d.topic}`)}</Badge>
                        {d.person_name && <Badge>{d.person_name}</Badge>}
                        <span className="text-xs text-stone-500 inline-flex items-center gap-1">
                          <Users size={12} />
                          {d.participants.map((p) => userName(p)).join(', ')}
                        </span>
                      </div>
                      {d.status === 'closed' && d.result_note && <p className="text-sm text-stone-600 mt-2 line-clamp-2">{d.result_note}</p>}
                    </div>
                    <div className="flex flex-col items-end gap-1.5 flex-shrink-0">
                      <span className="text-xs text-stone-500 whitespace-nowrap">{formatRelative(d.last_message_at ?? d.created_at)}</span>
                      {d.unread > 0 && (
                        <Badge tone="violet" className="tabular-nums">
                          {t('unread_count', { count: d.unread })}
                        </Badge>
                      )}
                      <span className="text-xs text-stone-400">{t('messages_count', { count: d.message_count })}</span>
                    </div>
                  </div>
                </Card>
              </Link>
            </li>
          ))}
        </ul>
      )}
      {creating && <NewDiscussionModal open onClose={() => setCreating(false)} />}
    </div>
  );
};
