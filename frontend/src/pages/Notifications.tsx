import { useEffect } from 'react';
import { Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Bell, CheckCheck } from 'lucide-react';
import { useNotificationStore } from '../hooks/useNotifications';
import { Button, Card, EmptyState, PageHeader } from '../ui';
import { formatRelative } from '../lib/format';
import { cn } from '../lib/cn';

export const Notifications = () => {
  const { t } = useTranslation();
  const { items, unread, load, markRead } = useNotificationStore();

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <div className="max-w-3xl">
      <PageHeader
        title={t('notifications')}
        icon={<Bell size={20} />}
        actions={
          unread > 0 && (
            <Button variant="secondary" size="sm" icon={<CheckCheck size={14} />} onClick={() => markRead()}>
              {t('mark_all_read')}
            </Button>
          )
        }
      />
      {items.length === 0 ? (
        <EmptyState icon={<Bell size={32} />} title={t('no_notifications')} />
      ) : (
        <Card padded={false}>
          <ul className="divide-y divide-stone-100">
            {items.map((n) => {
              const content = (
                <div className="flex gap-3">
                  <span className={cn('mt-1.5 h-2 w-2 rounded-full flex-shrink-0', n.read_at ? 'bg-transparent' : 'bg-violet-500')} />
                  <div className="min-w-0 flex-1">
                    <div className={cn('text-sm', n.read_at ? 'text-stone-600' : 'text-stone-900 font-medium')}>{n.title}</div>
                    {n.body && <div className="text-sm text-stone-500 mt-0.5 line-clamp-2">{n.body}</div>}
                    <div className="text-xs text-stone-400 mt-1">{formatRelative(n.created_at)}</div>
                  </div>
                </div>
              );
              return (
                <li key={n.id} className="hover:bg-stone-50">
                  {n.link ? (
                    <Link to={n.link} className="block px-4 py-3" onClick={() => !n.read_at && markRead(n.id)}>
                      {content}
                    </Link>
                  ) : (
                    <button type="button" className="block w-full text-left px-4 py-3" onClick={() => !n.read_at && markRead(n.id)}>
                      {content}
                    </button>
                  )}
                </li>
              );
            })}
          </ul>
        </Card>
      )}
    </div>
  );
};
