import { useTranslation } from 'react-i18next';
import { Clock, PhoneCall, PhoneOff } from 'lucide-react';
import { Badge } from '../../../ui';
import { formatTime } from '../../../lib/format';
import type { CampaignStatus, EntryStatus, QueueItem } from '../types';
import { campaignStatusTone, entryStatusTone, whenText } from '../utils';

export const EntryStatusBadge = ({ status }: { status: EntryStatus }) => {
  const { t } = useTranslation('campaigns');
  return <Badge tone={entryStatusTone[status]}>{t(`status_${status}`)}</Badge>;
};

export const CampaignStatusBadge = ({ status }: { status: CampaignStatus }) => {
  const { t } = useTranslation('campaigns');
  return <Badge tone={campaignStatusTone[status]}>{t(`campaign_status_${status}`)}</Badge>;
};

/** Reachable now / next window / unknown, from a queue item. */
export const ReachBadge = ({ item }: { item: Pick<QueueItem, 'reachable_now' | 'window_closes' | 'next_window'> }) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  if (item.reachable_now === null) {
    return (
      <Badge tone="stone">
        <Clock size={12} /> {t('reach_unknown')}
      </Badge>
    );
  }
  if (item.reachable_now) {
    return (
      <Badge tone="green">
        <PhoneCall size={12} /> {item.window_closes ? t('reach_now_until', { time: formatTime(item.window_closes) }) : t('reach_now')}
      </Badge>
    );
  }
  return (
    <Badge tone="amber">
      <PhoneOff size={12} /> {item.next_window ? t('reach_next', { when: whenText(item.next_window, tc('today')) }) : t('reach_closed')}
    </Badge>
  );
};

/** 1 = high, 2 = normal, 3 = low. */
export const PriorityBadge = ({ priority }: { priority: number }) => {
  const { t } = useTranslation('campaigns');
  if (priority === 2) return null;
  return <Badge tone={priority === 1 ? 'red' : 'stone'}>{t(`priority_${priority}`)}</Badge>;
};
