import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FileDown } from 'lucide-react';
import { Alert, Button, Checkbox, Field, Input, Modal, Tabs } from '../../ui';
import { downloadFile } from '../../lib/download';
import { formatDateTime } from '../../lib/format';
import { extractError } from '../../utils/apiError';
import type { Incident } from './types';

/** PDF export of selected entries or of a period. */
export const ExportDialog = ({ incidents, onClose }: { incidents: Incident[]; onClose: () => void }) => {
  const { t } = useTranslation('incidents');
  const { t: tc } = useTranslation('common');
  const [mode, setMode] = useState<'select' | 'period'>('select');
  const [selected, setSelected] = useState<number[]>(incidents.map((i) => i.id));
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  const [original, setOriginal] = useState(false);
  const [signature, setSignature] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const toggle = (id: number) => setSelected((s) => (s.includes(id) ? s.filter((x) => x !== id) : [...s, id]));
  const ready = mode === 'select' ? selected.length > 0 : true;

  const run = async () => {
    setBusy(true);
    setError(null);
    const params: Record<string, unknown> = { original, signature };
    if (mode === 'select') params.ids = selected.join(',');
    else {
      if (from) params.from = from;
      if (to) params.to = to;
    }
    try {
      await downloadFile('/incidents/export.pdf', params, 'incident-log.pdf');
      onClose();
    } catch (err) {
      setError(extractError(err, t('export_error')));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      title={t('export_title')}
      size="lg"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            {tc('cancel')}
          </Button>
          <Button icon={<FileDown size={15} />} onClick={run} loading={busy} disabled={!ready}>
            {tc('export_pdf')}
          </Button>
        </>
      }
    >
      {error && (
        <Alert tone="error" className="mb-3">
          {error}
        </Alert>
      )}
      <Tabs
        value={mode}
        onChange={setMode}
        items={[
          { value: 'select', label: t('export_select') },
          { value: 'period', label: t('export_period') },
        ]}
      />
      {mode === 'select' ? (
        <div className="space-y-2">
          <div className="flex gap-2">
            <Button variant="ghost" size="sm" onClick={() => setSelected(incidents.map((i) => i.id))}>
              {t('select_all')}
            </Button>
            <Button variant="ghost" size="sm" onClick={() => setSelected([])}>
              {t('select_none')}
            </Button>
          </div>
          <div className="max-h-72 overflow-y-auto space-y-1.5">
            {incidents.map((i) => (
              <Checkbox
                key={i.id}
                className="min-h-10 rounded-md border border-stone-200 px-3"
                checked={selected.includes(i.id)}
                onChange={() => toggle(i.id)}
                label={
                  <span>
                    <span className="font-medium">{formatDateTime(i.occurred_at)}</span> · {t(`cat_${i.category}`)}
                  </span>
                }
              />
            ))}
          </div>
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-3">
          <Field label={tc('from')}>
            <Input type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
          </Field>
          <Field label={tc('to')}>
            <Input type="date" value={to} onChange={(e) => setTo(e.target.value)} />
          </Field>
          <p className="col-span-2 text-xs text-stone-500">{t('export_period_hint')}</p>
        </div>
      )}
      <div className="mt-4 space-y-2 border-t border-stone-100 pt-3">
        <Checkbox label={t('export_original')} checked={original} onChange={(e) => setOriginal(e.target.checked)} />
        <Checkbox label={tc('signature')} checked={signature} onChange={(e) => setSignature(e.target.checked)} />
      </div>
    </Modal>
  );
};
