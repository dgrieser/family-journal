import { useTranslation } from 'react-i18next';
import { Select } from '../ui';
import { useChildren } from '../hooks/useChildren';

/** Select one child (person with is_child) of the family. value null = no child. */
export const ChildSelect = ({ value, onChange, allowEmpty = true, className }: { value: number | null; onChange: (id: number | null) => void; allowEmpty?: boolean; className?: string }) => {
  const { t } = useTranslation('common');
  const children = useChildren();
  return (
    <Select className={className} value={value ?? ''} onChange={(e) => onChange(e.target.value ? Number(e.target.value) : null)}>
      {allowEmpty && <option value="">{t('no_child')}</option>}
      {children.map((c) => (
        <option key={c.id} value={c.id}>
          {c.name}
        </option>
      ))}
    </Select>
  );
};
