import { useTranslation } from 'react-i18next';
import { Button, Modal } from '../../ui';
import type { EditScope } from './types';

/** Asks whether a change applies to one occurrence, this and following, or the whole series. */
export const ScopeDialog = ({
  open,
  mode,
  allowThis = true,
  onChoose,
  onCancel,
}: {
  open: boolean;
  mode: 'edit' | 'delete';
  allowThis?: boolean;
  onChoose: (scope: EditScope) => void;
  onCancel: () => void;
}) => {
  const { t } = useTranslation('calendar');
  const { t: tc } = useTranslation('common');
  const options: EditScope[] = allowThis ? ['this', 'following', 'all'] : ['following', 'all'];
  return (
    <Modal open={open} onClose={onCancel} size="sm" title={mode === 'delete' ? t('scope_delete_title') : t('scope_edit_title')}>
      <p className="text-sm text-stone-600 mb-4">{t('scope_hint')}</p>
      <div className="flex flex-col gap-2">
        {options.map((s) => (
          <Button key={s} size="lg" variant={mode === 'delete' && s === 'all' ? 'danger' : 'secondary'} className="justify-start" onClick={() => onChoose(s)}>
            {t(`scope_${s}`)}
          </Button>
        ))}
        <Button variant="ghost" size="lg" onClick={onCancel}>
          {tc('cancel')}
        </Button>
      </div>
    </Modal>
  );
};
