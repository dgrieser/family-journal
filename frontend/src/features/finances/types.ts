export type SplitMode = 'equal' | 'custom' | 'full_self';

export interface Share {
  user_id: number;
  basis_points: number;
  amount_cents?: number;
}

export interface Category {
  id: number;
  key: string | null;
  name: string;
  color: string | null;
  default_shares: Share[];
}

export interface Expense {
  id: number;
  title: string;
  amount_cents: number;
  currency: string;
  spent_on: string;
  paid_by_user_id: number | null;
  paid_by_name: string | null;
  split_mode: SplitMode;
  person_id: number | null;
  person_name: string | null;
  category_id: number | null;
  category_name: string | null;
  category_key: string | null;
  notes: string | null;
  receipt_file_id: number | null;
  plan_id: number | null;
  shares: Share[];
}

export interface CurrencyTotal {
  currency: string;
  amount_cents: number;
  count: number;
}

/** One page of GET /expenses?paged=true; count and totals cover the whole filter. */
export interface ExpenseList {
  items: Expense[];
  total_count: number;
  totals: CurrencyTotal[];
  offset: number;
  limit: number;
  has_more: boolean;
}

export interface Plan {
  id: number;
  title: string;
  amount_cents: number;
  currency: string;
  category_id: number | null;
  category_name: string | null;
  category_key: string | null;
  person_id: number | null;
  person_name: string | null;
  paid_by_user_id: number | null;
  paid_by_name: string | null;
  split_mode: SplitMode;
  interval: 'weekly' | 'monthly' | 'yearly';
  every_n: number;
  start_on: string;
  end_on: string | null;
  next_run: string | null;
  notes: string | null;
  expense_count: number;
  shares: Share[];
}

export interface ReportGroup {
  key: string;
  label: string;
  default_key: string | null;
  amount_cents: number;
  count: number;
}

export interface BalanceRow {
  user_id: number;
  name: string;
  paid_cents: number;
  share_cents: number;
  balance_cents: number;
}

export interface Report {
  currency: string;
  from: string;
  to: string;
  group: string;
  mode: 'total' | 'own';
  total_cents: number;
  count: number;
  groups: ReportGroup[];
  balance: BalanceRow[];
  other_currency_count: number;
}

export interface ReceiptResult {
  file_id: number;
  suggestion: { merchant: string; date: string; total_cents: number; currency: string; category_guess: string; category_id: number | null } | null;
  ai_error: string | null;
}
