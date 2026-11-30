import { ArrowLeftRight } from 'lucide-react';
import type { FeatureModule } from '../types';
import { HandoversPage } from './HandoversPage';
import { HandoverDetailPage } from './HandoverDetailPage';

const feature: FeatureModule = {
  routes: [
    { path: 'handovers', element: <HandoversPage /> },
    { path: 'handovers/:id', element: <HandoverDetailPage /> },
  ],
  nav: [
    {
      to: '/handovers',
      label: 'nav',
      ns: 'handovers',
      icon: <ArrowLeftRight size={17} />,
      section: 'care',
      order: 20,
      cap: 'journal.read',
    },
  ],
};

export default feature;
