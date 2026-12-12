import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Copy, Link2, Trash2 } from 'lucide-react';
import api from '../api';
import { Alert, Button, Field, Input, Modal, Select } from '../ui';
import { useAsync } from '../lib/useAsync';
import { formatDate } from '../lib/format';
import { extractError } from '../utils/apiError';

interface ShareLink {
  id: number;
  permission: 'read' | 'check';
  expires_at: string | null;
  created_at: string;
}

/** Create, list and revoke public share links of one object (target types are registered in the backend). */
export const ShareLinksDialog = ({ open, onClose, targetType, targetId, allowCheck = false }: { open: boolean; onClose: () => void; targetType: string; targetId: number; allowCheck?: boolean }) => {
  const { t } = useTranslation('common');
  const [permission, setPermission] = useState<'read' | 'check'>(allowCheck ? 'check' : 'read');
  const [days, setDays] = useState(30);
  const [created, setCreated] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const links = useAsync(
    () => (open ? api.get<ShareLink[]>('/share-links', { params: { target_type: targetType, target_id: targetId } }).then((r) => r.data) : Promise.resolve([])),
    [open, targetType, targetId],
  );

  const create = async () => {
    setError(null);
    try {
      const res = await api.post<{ url: string }>('/share-links', { target_type: targetType, target_id: targetId, permission, expires_days: days });
      setCreated(res.data.url);
      setCopied(false);
      void links.reload();
    } catch (err) {
      setError(extractError(err, t('error')));
    }
  };

  const revoke = async (id: number) => {
    await api.delete(`/share-links/${id}`);
    void links.reload();
  };

  const copy = async () => {
    if (!created) return;
    try {
      await navigator.clipboard.writeText(created);
      setCopied(true);
    } catch {
      /* clipboard blocked: the user can copy from the field */
    }
  };

  return (
    <Modal open={open} onClose={onClose} title={t('share_links')}>
      <div className="space-y-4">
        <p className="text-sm text-stone-500">{t('share_link_hint')}</p>
        {error && <Alert tone="error">{error}</Alert>}
        <div className="grid sm:grid-cols-2 gap-3">
          {allowCheck && (
            <Field label={t('status')}>
              <Select value={permission} onChange={(e) => setPermission(e.target.value as 'read' | 'check')}>
                <option value="check">{t('share_permission_check')}</option>
                <option value="read">{t('share_permission_read')}</option>
              </Select>
            </Field>
          )}
          <Field label={t('share_expires_days')}>
            <Input type="number" min={0} max={365} value={days} onChange={(e) => setDays(Number(e.target.value))} />
          </Field>
        </div>
        <Button icon={<Link2 size={15} />} onClick={create}>
          {t('share_link_create')}
        </Button>
        {created && (
          <div className="flex gap-2">
            <Input readOnly value={created} onFocus={(e) => e.currentTarget.select()} />
            <Button variant="secondary" icon={<Copy size={15} />} onClick={copy}>
              {copied ? t('share_link_copied') : t('share_link_copy')}
            </Button>
          </div>
        )}
        <div className="border-t border-stone-100 pt-3">
          {(links.data ?? []).length === 0 ? (
            <p className="text-sm text-stone-500">{t('no_share_links')}</p>
          ) : (
            <ul className="divide-y divide-stone-100">
              {(links.data ?? []).map((l) => (
                <li key={l.id} className="flex items-center justify-between py-2 text-sm">
                  <span>
                    {l.permission === 'check' ? t('share_permission_check') : t('share_permission_read')} · {formatDate(l.created_at)}
                    {l.expires_at && <> – {formatDate(l.expires_at)}</>}
                  </span>
                  <Button size="sm" variant="ghost" icon={<Trash2 size={13} />} onClick={() => revoke(l.id)}>
                    {t('share_link_revoke')}
                  </Button>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </Modal>
  );
};
