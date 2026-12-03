import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Check, X } from 'lucide-react';
import { Button, Input } from '../../ui';
import { extractError } from '../../utils/apiError';
import { calendarApi } from './api';

/** Accept or decline a confirmation request, with an optional comment. */
export const ConfirmationAnswer = ({ eventId, onDone, onError }: { eventId: number; onDone: () => void; onError: (msg: string) => void }) => {
  const { t } = useTranslation('calendar');
  const { t: tc } = useTranslation('common');
  const [comment, setComment] = useState('');
  const [busy, setBusy] = useState<'accepted' | 'declined' | null>(null);
  const answer = async (status: 'accepted' | 'declined') => {
    setBusy(status);
    try {
      await calendarApi.respond(eventId, status, comment.trim() || null);
      setComment('');
      onDone();
    } catch (err) {
      onError(extractError(err, tc('error')));
    } finally {
      setBusy(null);
    }
  };
  return (
    <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
      <Input className="flex-1" value={comment} maxLength={500} placeholder={t('confirm_comment_placeholder')} onChange={(e) => setComment(e.target.value)} />
      <div className="flex gap-2">
        <Button variant="success" className="flex-1 sm:flex-none min-h-[40px]" icon={<Check size={15} />} loading={busy === 'accepted'} disabled={busy !== null} onClick={() => answer('accepted')}>
          {t('confirm_accept')}
        </Button>
        <Button variant="secondary" className="flex-1 sm:flex-none min-h-[40px]" icon={<X size={15} />} loading={busy === 'declined'} disabled={busy !== null} onClick={() => answer('declined')}>
          {t('confirm_decline')}
        </Button>
      </div>
    </div>
  );
};
