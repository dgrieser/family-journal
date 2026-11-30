import { Baby } from 'lucide-react';
import type { FeatureModule } from '../types';
import { lazyNamed } from '../../lib/lazyNamed';
const ChildrenPage = lazyNamed(() => import('./ChildrenPage'), 'ChildrenPage');
const ChildDetailPage = lazyNamed(() => import('./ChildDetailPage'), 'ChildDetailPage');

const feature: FeatureModule = {
  routes: [
    { path: 'children', element: <ChildrenPage /> },
    { path: 'children/:id', element: <ChildDetailPage /> },
  ],
  nav: [
    {
      to: '/children',
      label: 'nav',
      ns: 'children',
      icon: <Baby size={17} />,
      section: 'care',
      order: 10,
      cap: 'child.emergency.read',
    },
  ],
};

export default feature;
