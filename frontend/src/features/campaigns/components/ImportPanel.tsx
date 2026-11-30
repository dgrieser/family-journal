import { useState, type ChangeEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Eye, FileUp, Upload } from 'lucide-react';
import { Alert, Button, Textarea } from '../../../ui';
import { extractError } from '../../../utils/apiError';
import { contactsApi } from '../api';
import { commitRows, defaultChoices, type ImportChoice } from '../importChoices';
import type { ImportResult, ImportRow } from '../types';
import { parsePasteList } from '../utils';
import { ImportPreview } from './ImportPreview';

/**
 * Import of several contacts: CSV (file or pasted text, parsed by the server) or a
 * pasted list "Name; Telefon; Website; Adresse" (parsed here). Both show the same
 * preview with duplicate hints before anything is saved.
 */
export const ImportPanel = ({ mode, campaignId, onDone }: { mode: 'csv' | 'paste'; campaignId?: number; onDone: (r: ImportResult) => void }) => {
  const { t } = useTranslation('campaigns');
  const { t: tc } = useTranslation('common');
  const [text, setText] = useState('');
  const [rows, setRows] = useState<ImportRow[] | null>(null);
  const [choices, setChoices] = useState<Record<number, ImportChoice>>({});
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const preview = async (input: string) => {
    setBusy(true);
    setError(null);
    try {
      const pasted = mode === 'paste' ? parsePasteList(input).map((contact) => ({ contact })) : [];
      if (mode === 'paste' && pasted.length === 0) {
        setError(t('import_empty'));
        return;
      }
      const res = await contactsApi.previewImport(mode === 'csv' ? { csv: input, campaign_id: campaignId ?? null } : { rows: pasted, campaign_id: campaignId ?? null });
      setRows(res.rows);
      setChoices(defaultChoices(res.rows));
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  const onFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    const content = await file.text();
    setText(content);
    void preview(content);
  };

  const commit = async () => {
    if (!rows) return;
    setBusy(true);
    setError(null);
    try {
      onDone(await contactsApi.commitImport({ rows: commitRows(rows, choices), campaign_id: campaignId ?? null }));
    } catch (err) {
      setError(extractError(err, tc('error')));
    } finally {
      setBusy(false);
    }
  };

  if (rows) {
    const importable = rows.filter((r) => !r.errors.length && choices[r.line]?.action !== 'skip').length;
    return (
      <div className="space-y-3">
        {error && <Alert tone="error">{error}</Alert>}
        <p className="text-sm text-stone-600">{t('import_preview_hint', { count: rows.length })}</p>
        <ImportPreview rows={rows} choices={choices} onChoice={(line, c) => setChoices({ ...choices, [line]: c })} />
        <div className="flex flex-wrap justify-end gap-2 pt-1">
          <Button variant="secondary" onClick={() => setRows(null)}>
            {tc('back')}
          </Button>
          <Button icon={<Upload size={15} />} loading={busy} disabled={importable === 0} onClick={commit}>
            {campaignId ? t('import_commit_campaign', { count: importable }) : t('import_commit', { count: importable })}
          </Button>
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-3">
      {error && <Alert tone="error">{error}</Alert>}
      {mode === 'csv' ? (
        <>
          <p className="text-sm text-stone-600">{t('import_csv_hint')}</p>
          <code className="block text-xs bg-stone-50 border border-stone-200 rounded p-2 break-all">name;specialty;phone;email;website;street;postal_code;city;hours</code>
          <label className="flex items-center justify-center gap-2 rounded-md border border-dashed border-stone-300 bg-stone-50 px-4 py-4 text-sm text-stone-600 cursor-pointer hover:bg-stone-100">
            <FileUp size={16} /> {t('import_choose_file')}
            <input type="file" accept=".csv,text/csv,text/plain" className="sr-only" onChange={onFile} />
          </label>
          <Textarea rows={5} value={text} onChange={(e) => setText(e.target.value)} placeholder={t('import_csv_placeholder')} className="font-mono text-xs" />
        </>
      ) : (
        <>
          <p className="text-sm text-stone-600">{t('import_paste_hint')}</p>
          <Textarea rows={8} value={text} onChange={(e) => setText(e.target.value)} placeholder={t('import_paste_placeholder')} className="text-sm" />
        </>
      )}
      <div className="flex justify-end">
        <Button icon={<Eye size={15} />} loading={busy} disabled={!text.trim()} onClick={() => preview(text)}>
          {t('import_preview')}
        </Button>
      </div>
    </div>
  );
};
