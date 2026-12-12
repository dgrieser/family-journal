import type { ComponentType, ReactNode } from 'react';
import type { RouteObject } from 'react-router-dom';

export type NavSection = 'overview' | 'organize' | 'care' | 'records' | 'settings';

export interface NavItem {
  /** Absolute app path, e.g. "/campaigns". */
  to: string;
  /** i18n key and namespace of the label. */
  label: string;
  ns: string;
  icon: ReactNode;
  section: NavSection;
  /** Capability required to see the item (see backend permissions.go). */
  cap?: string;
  /** Lower numbers come first inside a section. */
  order?: number;
}

/** Props of a public share view (rendered at /s/:token without login). */
export interface ShareViewProps {
  token: string;
  permission: 'read' | 'check';
  data: unknown;
  /** Re-fetches the shared data. */
  reload: () => void;
}

export interface FeatureModule {
  /** Routes below the app layout; paths are relative without leading slash, e.g. "campaigns/:id". */
  routes: RouteObject[];
  nav: NavItem[];
  /** Views for public share links by target type (e.g. { list: WishlistShareView }). */
  shareViews?: Record<string, ComponentType<ShareViewProps>>;
}
