import { MessagesSquare } from 'lucide-react';
import type { FeatureModule } from '../types';
import { DiscussionsPage } from './DiscussionsPage';
import { DiscussionDetailPage } from './DiscussionDetailPage';

const feature: FeatureModule = {
  routes: [
    { path: 'discussions', element: <DiscussionsPage /> },
    { path: 'discussions/:id', element: <DiscussionDetailPage /> },
  ],
  nav: [
    {
      to: '/discussions',
      label: 'nav',
      ns: 'discussions',
      icon: <MessagesSquare size={17} />,
      section: 'organize',
      order: 30,
      cap: 'discussions.join',
    },
  ],
};

export default feature;
