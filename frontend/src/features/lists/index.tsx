import { ListChecks } from 'lucide-react';
import type { FeatureModule } from '../types';
import { ListsPage } from './ListsPage';
import { ListDetailPage } from './ListDetailPage';
import { PublicListView } from './PublicListView';

const feature: FeatureModule = {
  routes: [
    { path: 'lists', element: <ListsPage /> },
    { path: 'lists/:id', element: <ListDetailPage /> },
  ],
  nav: [
    {
      to: '/lists',
      label: 'nav',
      ns: 'lists',
      icon: <ListChecks size={17} />,
      section: 'organize',
      order: 20,
      cap: 'lists.read',
    },
  ],
  shareViews: { list: PublicListView },
};

export default feature;
