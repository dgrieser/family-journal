import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { FileDown, FileSpreadsheet } from 'lucide-react';
import { Button } from '../ui';
import { downloadFile } from '../lib/download';

/** PDF and CSV download buttons for an export endpoint pair (pdfPath / csvPath). */
export const ExportButtons = ({ pdfPath, csvPath, params, size = 'sm' }: { pdfPath?: string; csvPath?: string; params?: Record<string, unknown>; size?: 'sm' | 'md' }) => {
  const { t } = useTranslation('common');
  const [busy, setBusy] = useState<'pdf' | 'csv' | null>(null);
  const run = async (kind: 'pdf' | 'csv', path: string) => {
    setBusy(kind);
    try {
      await downloadFile(path, params, `export.${kind}`);
    } finally {
      setBusy(null);
    }
  };
  return (
    <>
      {pdfPath && (
        <Button variant="secondary" size={size} icon={<FileDown size={14} />} loading={busy === 'pdf'} onClick={() => run('pdf', pdfPath)}>
          {t('export_pdf')}
        </Button>
      )}
      {csvPath && (
        <Button variant="secondary" size={size} icon={<FileSpreadsheet size={14} />} loading={busy === 'csv'} onClick={() => run('csv', csvPath)}>
          {t('export_csv')}
        </Button>
      )}
    </>
  );
};
