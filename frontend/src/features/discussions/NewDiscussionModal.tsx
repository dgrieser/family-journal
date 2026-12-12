import { useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import api from '../../api';
import { useAuthStore } from '../../store';
import { userName } from '../../types';
import { Alert, Button, Checkbox, Field, Input, Modal, Textarea } from '../../ui';
import { ChildSelect } from '../../components/ChildSelect';
import { extractError } from '../../utils/apiError';
import { TOPICS, type DiscussionDetail, type Topic } from './types';
import { TopicChips } from './TopicChips';
import { useToneGate } from './tone';
import { useDiscussionMembers } from './members';

export const NewDiscussionModal = ({ open, onClose }: { open: boolean; onClose: () => void }) => {
  const { t } = useTranslation('discussions');
  const { t: tc } = useTranslation('common');
  const navigate = useNavigate();
  const me = useAuthStore((s) => s.user?.id);
  const members = useDiscussionMembers();
  const tone = useToneGate();
  const [title, setTitle] = useState('');
  const [topic, setTopic] = useState<Topic>('other');
  const [personId, setPersonId] = useState<number | null>(null);
  const [selected, setSelected] = useState<number[] | null>(null);
  const [message, setMessage] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const list = members.data ?? [];
  // Default: all owners and parents plus the creator.
  const chosen = selected ?? list.filter((m) => m.role === 'owner' || m.role === 'parent' || m.user_id === me).map((m) => m.user_id);

  const toggle = (id: number) => setSelected(chosen.includes(id) ? chosen.filter((x) => x !== id) : [...chosen, id]);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!title.trim()) return;
    const form = e.currentTarget;
    if (message.trim() && !(await tone.approve(message, setMessage))) return;
    // Closed during the tone check: the draft was discarded, do not publish it.
    if (!form.isConnected) return;
    setSaving(true);
    setError(null);
    try {
      const res = await api.post<DiscussionDetail>('/discussions', {
        title: title.trim(),
        topic,
        person_id: personId,
        participant_ids: chosen,
        message: message.trim(),
      });
      onClose();
      navigate(`/discussions/${res.data.id}`);
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      open={open}
      onClose={onClose}
      title={t('new')}
      size="lg"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="new-discussion" loading={saving || tone.checking} disabled={!title.trim()}>
            {t('start')}
          </Button>
        </>
      }
    >
      <form id="new-discussion" onSubmit={submit} className="space-y-4">
        {error && <Alert tone="error">{error}</Alert>}
        <Field label={tc('title')}>
          <Input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} placeholder={t('title_placeholder')} required autoFocus />
        </Field>
        <div>
          <span className="block text-sm font-medium text-stone-700 mb-1.5">{t('topic')}</span>
          <TopicChips value={topic} onChange={(v) => setTopic(v ?? 'other')} topics={TOPICS} />
        </div>
        <Field label={tc('child')}>
          <ChildSelect value={personId} onChange={setPersonId} />
        </Field>
        <div>
          <span className="block text-sm font-medium text-stone-700 mb-1.5">{t('participants')}</span>
          <div className="grid gap-2 sm:grid-cols-2">
            {list.map((m) => (
              <Checkbox
                key={m.user_id}
                className="min-h-10 rounded-md border border-stone-200 px-3"
                label={`${userName(m)}${m.user_id === me ? ` (${t('you')})` : ''}`}
                checked={chosen.includes(m.user_id) || m.user_id === me}
                disabled={m.user_id === me}
                onChange={() => toggle(m.user_id)}
              />
            ))}
          </div>
          <p className="text-xs text-stone-500 mt-1.5">{t('participants_hint')}</p>
        </div>
        <Field label={t('first_message')} hint={t('first_message_hint')}>
          <Textarea value={message} onChange={(e) => setMessage(e.target.value)} rows={4} maxLength={5000} />
        </Field>
      </form>
      {tone.dialog}
    </Modal>
  );
};
