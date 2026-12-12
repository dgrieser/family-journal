import { ListChecks } from 'lucide-react';
import type { FeatureModule } from '../types';
import { lazyNamed } from '../../lib/lazyNamed';
const ListsPage = lazyNamed(() => import('./ListsPage'), 'ListsPage');
const ListDetailPage = lazyNamed(() => import('./ListDetailPage'), 'ListDetailPage');
const PublicListView = lazyNamed(() => import('./PublicListView'), 'PublicListView');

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
