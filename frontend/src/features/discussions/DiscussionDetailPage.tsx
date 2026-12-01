import { useEffect, useRef, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { ArrowLeft, CheckCircle2, Lock, RotateCcw, Send, Users } from 'lucide-react';
import api from '../../api';
import { useAuthStore } from '../../store';
import { userName } from '../../types';
import { Alert, Badge, Button, Card, Checkbox, Field, Modal, Spinner, Textarea } from '../../ui';
import { ExportButtons } from '../../components/ExportButtons';
import { useAsync } from '../../lib/useAsync';
import { formatDateTime } from '../../lib/format';
import { cn } from '../../lib/cn';
import { extractError } from '../../utils/apiError';
import { topicTone, type DiscussionDetail, type DiscussionMessage } from './types';
import { useToneGate } from './tone';
import { useDiscussionMembers } from './members';

const POLL_MS = 30_000;

export const DiscussionDetailPage = () => {
  const { t } = useTranslation('discussions');
  const { t: tc } = useTranslation('common');
  const { id } = useParams();
  const navigate = useNavigate();
  const me = useAuthStore((s) => s.user?.id);
  const data = useAsync(() => api.get<DiscussionDetail>(`/discussions/${id}`).then((r) => r.data), [id]);
  const { reload } = data;
  const [error, setError] = useState<string | null>(null);
  const [closing, setClosing] = useState(false);
  const [editingParticipants, setEditingParticipants] = useState(false);
  const [signature, setSignature] = useState(false);
  const endRef = useRef<HTMLDivElement>(null);
  const count = data.data?.messages.length ?? 0;

  // New messages of others arrive by polling while the page is visible.
  useEffect(() => {
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') void reload();
    }, POLL_MS);
    return () => window.clearInterval(timer);
  }, [reload]);

  useEffect(() => {
    if (count > 0) endRef.current?.scrollIntoView({ block: 'end' });
  }, [count]);

  const d = data.data;
  if (data.loading && !d) return <Spinner />;
  if (!d) return <Alert tone="error">{data.error}</Alert>;

  const reopen = async () => {
    setError(null);
    try {
      const res = await api.post<DiscussionDetail>(`/discussions/${d.id}/reopen`);
      data.setData(res.data);
    } catch (err) {
      setError(extractError(err, tc('error')));
    }
  };

  return (
    <div className="max-w-3xl flex flex-col min-h-[calc(100vh-8rem)]">
      <Link to="/discussions" className="inline-flex items-center gap-1.5 text-sm text-stone-500 hover:text-stone-800 mb-3 min-h-10">
        <ArrowLeft size={16} /> {t('back')}
      </Link>
      <div className="mb-4">
        <h1 className="text-xl font-semibold text-stone-900 break-words">{d.title}</h1>
        <div className="flex flex-wrap items-center gap-1.5 mt-2">
          <Badge tone={topicTone(d.topic)}>{t(`topic_${d.topic}`)}</Badge>
          {d.person_name && <Badge>{d.person_name}</Badge>}
          <Badge tone={d.status === 'open' ? 'violet' : 'green'}>{d.status === 'open' ? t('status_open') : t('status_closed')}</Badge>
        </div>
        <div className="mt-2 text-sm text-stone-600 flex items-start gap-1.5">
          <Users size={15} className="mt-0.5 flex-shrink-0 text-stone-400" />
          <span>{d.participants.map((p) => (p.user_id === me ? `${userName(p)} (${t('you')})` : userName(p))).join(', ')}</span>
        </div>
        <div className="flex flex-wrap items-center gap-2 mt-3">
          {d.can_manage && (
            <Button variant="secondary" size="sm" icon={<Users size={14} />} onClick={() => setEditingParticipants(true)} className="min-h-10">
              {t('edit_participants')}
            </Button>
          )}
          {d.can_post && d.status === 'open' && (
            <Button variant="secondary" size="sm" icon={<CheckCircle2 size={14} />} onClick={() => setClosing(true)} className="min-h-10">
              {t('close')}
            </Button>
          )}
          {d.can_post && d.status === 'closed' && (
            <Button variant="secondary" size="sm" icon={<RotateCcw size={14} />} onClick={reopen} className="min-h-10">
              {t('reopen')}
            </Button>
          )}
          <ExportButtons pdfPath={`/discussions/${d.id}/export.pdf`} csvPath={`/discussions/${d.id}/export.csv`} params={{ signature }} />
          <Checkbox label={tc('signature')} checked={signature} onChange={(e) => setSignature(e.target.checked)} />
        </div>
      </div>

      {error && (
        <Alert tone="error" onDismiss={() => setError(null)} className="mb-3">
          {error}
        </Alert>
      )}

      {d.status === 'closed' && d.result_note && (
        <Card className="mb-4 border-emerald-200 bg-emerald-50/60">
          <div className="text-xs font-semibold uppercase tracking-wide text-emerald-700 mb-1">{t('result')}</div>
          <p className="text-sm text-stone-800 whitespace-pre-wrap break-words">{d.result_note}</p>
          {d.closed_at && <p className="text-xs text-stone-500 mt-1.5">{formatDateTime(d.closed_at)}</p>}
        </Card>
      )}

      <div className="flex-1 space-y-3 pb-4">
        {d.messages.length === 0 ? (
          <p className="text-sm text-stone-500 text-center py-8">{t('no_messages')}</p>
        ) : (
          d.messages.map((m) => <MessageRow key={m.id} m={m} mine={m.user_id === me} />)
        )}
        <div ref={endRef} />
      </div>

      {d.status === 'open' && d.can_post ? (
        <Composer discussionId={d.id} onSent={() => void reload()} />
      ) : d.status === 'closed' ? (
        <div className="sticky bottom-0 bg-stone-50/95 backdrop-blur py-3 text-sm text-stone-500 flex items-center gap-2">
          <Lock size={14} /> {t('closed_hint')}
        </div>
      ) : null}
      <p className="text-xs text-stone-400 mt-2">{t('immutable_hint')}</p>

      {closing && (
        <CloseModal
          id={d.id}
          onClose={() => setClosing(false)}
          onDone={(next) => {
            setClosing(false);
            data.setData(next);
          }}
        />
      )}
      {editingParticipants && (
        <ParticipantsModal
          discussion={d}
          onClose={() => setEditingParticipants(false)}
          onDone={(next) => {
            setEditingParticipants(false);
            // Without a result the member removed themselves and no longer sees the thread.
            if (next) data.setData(next);
            else navigate('/discussions');
          }}
        />
      )}
    </div>
  );
};

const MessageRow = ({ m, mine }: { m: DiscussionMessage; mine: boolean }) => {
  const { t } = useTranslation('discussions');
  const author = m.author || t('former_member');
  if (m.kind !== 'message') {
    return (
      <div className="flex justify-center">
        <div className={cn('max-w-[90%] rounded-md border px-3 py-2 text-sm text-center', m.kind === 'closed' ? 'border-emerald-200 bg-emerald-50 text-emerald-900' : 'border-stone-200 bg-stone-100 text-stone-700')}>
          <div className="font-medium">{m.kind === 'closed' ? t('event_closed', { name: author }) : t('event_reopened', { name: author })}</div>
          {m.kind === 'closed' && m.text && <p className="mt-1 whitespace-pre-wrap break-words">{m.text}</p>}
          <div className="text-xs opacity-70 mt-1">{formatDateTime(m.created_at)}</div>
        </div>
      </div>
    );
  }
  return (
    <div className={cn('flex', mine ? 'justify-end' : 'justify-start')}>
      <div className={cn('max-w-[85%] rounded-lg px-3.5 py-2.5 border', mine ? 'bg-violet-50 border-violet-200' : 'bg-white border-stone-200')}>
        <div className="flex items-baseline justify-between gap-3 mb-1">
          <span className="text-xs font-semibold text-stone-700">{mine ? t('you') : author}</span>
          <span className="text-xs text-stone-400 whitespace-nowrap">{formatDateTime(m.created_at)}</span>
        </div>
        <p className="text-sm text-stone-800 whitespace-pre-wrap break-words">{m.text}</p>
      </div>
    </div>
  );
};

const Composer = ({ discussionId, onSent }: { discussionId: number; onSent: () => void }) => {
  const { t } = useTranslation('discussions');
  const { t: tc } = useTranslation('common');
  const tone = useToneGate();
  const [text, setText] = useState('');
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const send = async (e?: FormEvent) => {
    e?.preventDefault();
    if (!text.trim() || sending) return;
    if (!(await tone.approve(text, setText))) return;
    setSending(true);
    setError(null);
    try {
      await api.post(`/discussions/${discussionId}/messages`, { text: text.trim() });
      // Keep what was typed while sending.
      setText((draft) => (draft === text ? '' : draft));
      onSent();
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setSending(false);
    }
  };

  return (
    <form onSubmit={send} className="sticky bottom-0 -mx-4 px-4 sm:mx-0 sm:px-0 bg-stone-50/95 backdrop-blur pt-2 pb-3 border-t border-stone-200 sm:border-0">
      {error && (
        <Alert tone="error" onDismiss={() => setError(null)} className="mb-2">
          {error}
        </Alert>
      )}
      <div className="flex items-end gap-2">
        <Textarea
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) void send();
          }}
          placeholder={t('composer_placeholder')}
          rows={2}
          maxLength={5000}
          className="min-h-[48px] flex-1"
          aria-label={t('composer_placeholder')}
        />
        <Button type="submit" icon={<Send size={16} />} loading={sending || tone.checking} disabled={!text.trim()} className="min-h-12 px-4" aria-label={t('send')}>
          <span className="hidden sm:inline">{t('send')}</span>
        </Button>
      </div>
      {tone.dialog}
    </form>
  );
};

const CloseModal = ({ id, onClose, onDone }: { id: number; onClose: () => void; onDone: (d: DiscussionDetail) => void }) => {
  const { t } = useTranslation('discussions');
  const { t: tc } = useTranslation('common');
  const [note, setNote] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!note.trim()) return;
    setSaving(true);
    try {
      const res = await api.post<DiscussionDetail>(`/discussions/${id}/close`, { result_note: note.trim() });
      onDone(res.data);
    } catch (err) {
      setError(extractError(err, tc('error')));
      setSaving(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={t('close_title')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button type="submit" form="close-discussion" variant="success" loading={saving} disabled={!note.trim()}>
            {t('close')}
          </Button>
        </>
      }
    >
      <form id="close-discussion" onSubmit={submit} className="space-y-3">
        {error && <Alert tone="error">{error}</Alert>}
        <Field label={t('result')} hint={t('result_hint')}>
          <Textarea value={note} onChange={(e) => setNote(e.target.value)} rows={4} maxLength={2000} required autoFocus />
        </Field>
      </form>
    </Modal>
  );
};

const ParticipantsModal = ({ discussion, onClose, onDone }: { discussion: DiscussionDetail; onClose: () => void; onDone: (d: DiscussionDetail | null) => void }) => {
  const { t } = useTranslation('discussions');
  const { t: tc } = useTranslation('common');
  const members = useDiscussionMembers();
  const [chosen, setChosen] = useState<number[]>(discussion.participants.map((p) => p.user_id));
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const toggle = (uid: number) => setChosen((c) => (c.includes(uid) ? c.filter((x) => x !== uid) : [...c, uid]));
  const save = async () => {
    if (!members.data) return;
    setSaving(true);
    try {
      // Former or ineligible members have no checkbox; never submit them.
      const eligible = new Set((members.data ?? []).map((m) => m.user_id));
      const res = await api.put<DiscussionDetail>(`/discussions/${discussion.id}/participants`, { user_ids: chosen.filter((id) => eligible.has(id)) });
      onDone(res.status === 204 ? null : res.data);
    } catch (err) {
      setError(extractError(err, tc('error')));
      setSaving(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={t('edit_participants')}
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          {members.error && (
            <Button variant="secondary" onClick={() => void members.reload()} loading={members.loading}>
              {tc('retry')}
            </Button>
          )}
          {/* Without the member list, saving would drop every participant. */}
          <Button onClick={save} loading={saving} disabled={chosen.length === 0 || !members.data || members.loading}>
            {tc('save')}
          </Button>
        </>
      }
    >
      {error && (
        <Alert tone="error" className="mb-3">
          {error}
        </Alert>
      )}
      {members.loading && !members.data ? (
        <Spinner />
      ) : (
        <div className="grid gap-2">
          {(members.data ?? []).map((m) => (
            <Checkbox
              key={m.user_id}
              className="min-h-10 rounded-md border border-stone-200 px-3"
              label={userName(m)}
              checked={chosen.includes(m.user_id) || m.user_id === discussion.created_by}
              disabled={m.user_id === discussion.created_by}
              onChange={() => toggle(m.user_id)}
            />
          ))}
        </div>
      )}
      <p className="text-xs text-stone-500 mt-3">{t('participants_edit_hint')}</p>
    </Modal>
  );
};
