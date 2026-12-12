import { useTranslation } from 'react-i18next';
import { Construction } from 'lucide-react';
import { EmptyState } from '../ui';

export const ComingSoon = () => {
  const { t } = useTranslation('common');
  return <EmptyState icon={<Construction size={32} />} title={t('coming_soon')} />;
};
