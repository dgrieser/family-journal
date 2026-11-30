import { Gift, ListChecks, Luggage, ShoppingCart } from 'lucide-react';
import type { ListKind } from './types';

export const kindIcon = (kind: ListKind, size = 16) => {
  switch (kind) {
    case 'shopping':
      return <ShoppingCart size={size} />;
    case 'packing':
      return <Luggage size={size} />;
    case 'wishlist':
      return <Gift size={size} />;
    default:
      return <ListChecks size={size} />;
  }
};

/** True when an ISO time lies in the past. */
export const isPast = (iso: string | null | undefined): boolean => !!iso && new Date(iso).getTime() < Date.now();
