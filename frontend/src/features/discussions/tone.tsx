/* The tone check is one reusable unit (hooks plus their dialog), so this file exports both. */
/* eslint-disable react-refresh/only-export-components */
import { useCallback, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { AlertTriangle, Pencil, Send, Sparkles } from 'lucide-react';
import api from '../../api';
import { Badge, Button, Modal } from '../../ui';

export interface ToneResult {
  level: 'ok' | 'tense' | 'hostile';
  reasons: string[];
  suggestion: string | null;
  source: 'ai' | 'local';
}

/** Checks the tone of a text with POST /ai/tone (AI when enabled, else a local word check). The text is not stored. */
export const useToneCheck = () => {
  const { i18n } = useTranslation();
  const check = useCallback(
    async (text: string): Promise<ToneResult> => {
      const res = await api.post<ToneResult>('/ai/tone', { text, locale: i18n.language === 'en' ? 'en' : 'de' });
      return res.data;
    },
    [i18n.language],
  );
  return { check };
};

interface ToneDialogProps {
  result: ToneResult | null;
  onUseSuggestion: (suggestion: string) => void;
  onEdit: () => void;
  onSendAnyway: () => void;
}

/** Shows the reasons of a tense/hostile result with "use suggestion", "edit" and "send anyway". */
export const ToneDialog = ({ result, onUseSuggestion, onEdit, onSendAnyway }: ToneDialogProps) => {
  const { t } = useTranslation('discussions');
  if (!result) return null;
  const hostile = result.level === 'hostile';
  return (
    <Modal
      open
      onClose={onEdit}
      title={
        <span className="inline-flex items-center gap-2">
          <AlertTriangle size={18} className={hostile ? 'text-red-500' : 'text-amber-500'} />
          {t('tone.title')}
        </span>
      }
      footer={
        <>
          <Button variant="ghost" icon={<Send size={15} />} onClick={onSendAnyway} className="min-h-10">
            {t('tone.send_anyway')}
          </Button>
          <Button variant="secondary" icon={<Pencil size={15} />} onClick={onEdit} className="min-h-10">
            {t('tone.edit')}
          </Button>
          {result.suggestion && (
            <Button icon={<Sparkles size={15} />} onClick={() => onUseSuggestion(result.suggestion as string)} className="min-h-10">
              {t('tone.use_suggestion')}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-4">
        <div className="flex flex-wrap items-center gap-2">
          <Badge tone={hostile ? 'red' : 'amber'}>{t(`tone.level_${result.level}`)}</Badge>
          <span className="text-xs text-stone-500">{result.source === 'ai' ? t('tone.source_ai') : t('tone.source_local')}</span>
        </div>
        <p className="text-sm text-stone-600">{hostile ? t('tone.intro_hostile') : t('tone.intro_tense')}</p>
        {result.reasons.length > 0 && (
          <ul className="list-disc pl-5 space-y-1 text-sm text-stone-700">
            {result.reasons.map((r) => (
              <li key={r}>{r}</li>
            ))}
          </ul>
        )}
        {result.suggestion && (
          <div className="rounded-md border border-violet-200 bg-violet-50 p-3">
            <div className="text-xs font-semibold uppercase tracking-wide text-violet-700 mb-1.5 flex items-center gap-1.5">
              <Sparkles size={13} /> {t('tone.suggestion')}
            </div>
            <p className="text-sm text-stone-800 whitespace-pre-wrap break-words">{result.suggestion}</p>
          </div>
        )}
      </div>
    </Modal>
  );
};

interface Pending {
  result: ToneResult;
  resolve: (send: boolean) => void;
  onReplace: (text: string) => void;
}

/**
 * Gate for "send" buttons. Usage:
 *   const tone = useToneGate();
 *   if (!(await tone.approve(text, setText))) return; // then send
 *   ...
 *   {tone.dialog}
 * approve() resolves true when the text may be sent now: tone ok, the check failed (network),
 * or the user chose "send anyway". It resolves false for "edit" and "use suggestion"; the
 * latter puts the suggestion into the editor through onReplace and lets it pass next time.
 */
export const useToneGate = () => {
  const { check } = useToneCheck();
  const [pending, setPending] = useState<Pending | null>(null);
  const [checking, setChecking] = useState(false);
  const busy = useRef(false);
  const accepted = useRef<string | null>(null);

  const approve = useCallback(
    async (text: string, onReplace: (text: string) => void): Promise<boolean> => {
      const trimmed = text.trim();
      if (!trimmed) return true;
      if (accepted.current === trimmed) return true;
      if (busy.current) return false;
      busy.current = true;
      setChecking(true);
      let result: ToneResult;
      try {
        result = await check(trimmed);
      } catch {
        return true;
      } finally {
        busy.current = false;
        setChecking(false);
      }
      if (result.level === 'ok') return true;
      return new Promise<boolean>((resolve) => setPending({ result, resolve, onReplace }));
    },
    [check],
  );

  const finish = (send: boolean) => {
    pending?.resolve(send);
    setPending(null);
  };

  const dialog: ReactNode = (
    <ToneDialog
      result={pending?.result ?? null}
      onEdit={() => finish(false)}
      onSendAnyway={() => finish(true)}
      onUseSuggestion={(s) => {
        accepted.current = s.trim();
        pending?.onReplace(s);
        finish(false);
      }}
    />
  );

  return { approve, checking, dialog };
};
