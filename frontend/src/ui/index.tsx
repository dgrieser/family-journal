/**
 * Shared UI building blocks. Use these in every feature for a consistent look:
 * stone/violet palette, rounded-lg cards with a stone-200 border, 14px base text.
 */
import { useEffect, useId, type ButtonHTMLAttributes, type InputHTMLAttributes, type ReactNode, type SelectHTMLAttributes, type TextareaHTMLAttributes } from 'react';
import { AlertCircle, CheckCircle, Info, Loader2, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '../lib/cn';
import { isTopDialog } from '../lib/dialogs';

type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'success';
type ButtonSize = 'sm' | 'md' | 'lg';

const buttonVariants: Record<ButtonVariant, string> = {
  primary: 'bg-violet-600 text-white hover:bg-violet-500 disabled:bg-violet-300',
  secondary: 'bg-white text-stone-700 border border-stone-200 hover:bg-stone-50 disabled:text-stone-400',
  ghost: 'text-stone-600 hover:bg-stone-100 disabled:text-stone-300',
  danger: 'bg-red-600 text-white hover:bg-red-500 disabled:bg-red-300',
  success: 'bg-emerald-600 text-white hover:bg-emerald-500 disabled:bg-emerald-300',
};
const buttonSizes: Record<ButtonSize, string> = {
  sm: 'px-2.5 py-1.5 text-xs gap-1.5',
  md: 'px-3.5 py-2 text-sm gap-2',
  lg: 'px-5 py-3 text-base gap-2',
};

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  icon?: ReactNode;
  loading?: boolean;
}

export const Button = ({ variant = 'primary', size = 'md', icon, loading, className, children, disabled, type = 'button', ...rest }: ButtonProps) => (
  <button
    type={type}
    disabled={disabled || loading}
    className={cn(
      'inline-flex items-center justify-center rounded-md font-medium transition-colors focus:outline-none focus-visible:ring-2 focus-visible:ring-violet-500 focus-visible:ring-offset-1 disabled:cursor-not-allowed whitespace-nowrap',
      buttonVariants[variant],
      buttonSizes[size],
      className,
    )}
    {...rest}
  >
    {loading ? <Loader2 size={size === 'sm' ? 13 : 15} className="animate-spin" /> : icon}
    {children}
  </button>
);

export const IconButton = ({ label, className, children, ...rest }: ButtonHTMLAttributes<HTMLButtonElement> & { label: string }) => (
  <button
    type="button"
    aria-label={label}
    title={label}
    className={cn('p-1.5 rounded-md text-stone-400 hover:text-stone-700 hover:bg-stone-100 transition-colors disabled:opacity-40', className)}
    {...rest}
  >
    {children}
  </button>
);

export const Card = ({ className, children, padded = true }: { className?: string; children: ReactNode; padded?: boolean }) => (
  <div className={cn('bg-white rounded-lg border border-stone-200', padded && 'p-4 md:p-5', className)}>{children}</div>
);

export const PageHeader = ({ title, icon, actions, subtitle }: { title: ReactNode; icon?: ReactNode; actions?: ReactNode; subtitle?: ReactNode }) => (
  <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between mb-5">
    <div className="min-w-0">
      <h1 className="text-xl font-semibold text-stone-900 flex items-center gap-2">
        {icon && <span className="text-stone-400">{icon}</span>}
        <span className="truncate">{title}</span>
      </h1>
      {subtitle && <p className="text-sm text-stone-500 mt-1">{subtitle}</p>}
    </div>
    {actions && <div className="flex flex-wrap gap-2 sm:justify-end">{actions}</div>}
  </div>
);

export const SectionTitle = ({ children, actions }: { children: ReactNode; actions?: ReactNode }) => (
  <div className="flex items-center justify-between mb-3">
    <h2 className="text-sm font-semibold uppercase tracking-wide text-stone-500">{children}</h2>
    {actions}
  </div>
);

const fieldBase =
  'block w-full border border-stone-200 rounded-md px-3 py-2 text-sm text-stone-800 bg-white placeholder:text-stone-400 focus:outline-none focus:border-violet-500 focus:ring-1 focus:ring-violet-500 transition disabled:bg-stone-50 disabled:text-stone-500';

export const Field = ({ label, hint, error, children, className }: { label?: ReactNode; hint?: ReactNode; error?: string; children: ReactNode; className?: string }) => (
  <label className={cn('block', className)}>
    {label && <span className="block text-sm font-medium text-stone-700 mb-1.5">{label}</span>}
    {children}
    {hint && !error && <span className="block text-xs text-stone-500 mt-1">{hint}</span>}
    {error && <span className="block text-xs text-red-600 mt-1">{error}</span>}
  </label>
);

export const Input = ({ className, ...rest }: InputHTMLAttributes<HTMLInputElement>) => <input className={cn(fieldBase, className)} {...rest} />;

export const Textarea = ({ className, ...rest }: TextareaHTMLAttributes<HTMLTextAreaElement>) => (
  <textarea className={cn(fieldBase, 'min-h-[80px]', className)} {...rest} />
);

export const Select = ({ className, children, ...rest }: SelectHTMLAttributes<HTMLSelectElement>) => (
  <select className={cn(fieldBase, 'pr-8', className)} {...rest}>
    {children}
  </select>
);

export const Checkbox = ({ label, className, ...rest }: InputHTMLAttributes<HTMLInputElement> & { label: ReactNode }) => {
  const id = useId();
  return (
    <div className={cn('flex items-center gap-2', className)}>
      <input id={id} type="checkbox" className="h-4 w-4 rounded border-stone-300 text-violet-600 focus:ring-violet-500" {...rest} />
      <label htmlFor={id} className="text-sm text-stone-700 select-none">
        {label}
      </label>
    </div>
  );
};

type Tone = 'stone' | 'violet' | 'green' | 'amber' | 'red' | 'blue' | 'sky';
const toneClasses: Record<Tone, string> = {
  stone: 'bg-stone-100 text-stone-700 border-stone-200',
  violet: 'bg-violet-50 text-violet-700 border-violet-200',
  green: 'bg-emerald-50 text-emerald-700 border-emerald-200',
  amber: 'bg-amber-50 text-amber-800 border-amber-200',
  red: 'bg-red-50 text-red-700 border-red-200',
  blue: 'bg-blue-50 text-blue-700 border-blue-200',
  sky: 'bg-sky-50 text-sky-700 border-sky-200',
};

export const Badge = ({ tone = 'stone', children, className }: { tone?: Tone; children: ReactNode; className?: string }) => (
  <span className={cn('inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-medium whitespace-nowrap', toneClasses[tone], className)}>
    {children}
  </span>
);

export const Alert = ({ tone = 'info', children, onDismiss, className }: { tone?: 'info' | 'success' | 'error' | 'warning'; children: ReactNode; onDismiss?: () => void; className?: string }) => {
  const styles = {
    info: 'bg-sky-50 border-sky-200 text-sky-800',
    success: 'bg-emerald-50 border-emerald-200 text-emerald-800',
    error: 'bg-red-50 border-red-200 text-red-700',
    warning: 'bg-amber-50 border-amber-200 text-amber-800',
  }[tone];
  const Icon = tone === 'success' ? CheckCircle : tone === 'info' ? Info : AlertCircle;
  return (
    <div className={cn('flex items-start gap-2 rounded-md border px-3.5 py-2.5 text-sm', styles, className)} role={tone === 'error' ? 'alert' : 'status'}>
      <Icon size={16} className="mt-0.5 flex-shrink-0" />
      <div className="flex-1 min-w-0">{children}</div>
      {onDismiss && (
        <button type="button" onClick={onDismiss} className="opacity-60 hover:opacity-100" aria-label="Dismiss">
          <X size={15} />
        </button>
      )}
    </div>
  );
};

export const Spinner = ({ className }: { className?: string }) => (
  <div className={cn('flex justify-center py-10 text-stone-400', className)}>
    <Loader2 className="animate-spin" size={22} />
  </div>
);

export const EmptyState = ({ icon, title, children, action }: { icon?: ReactNode; title: ReactNode; children?: ReactNode; action?: ReactNode }) => (
  <div className="text-center py-12 px-4 border border-dashed border-stone-300 rounded-lg bg-white/60">
    {icon && <div className="mx-auto mb-3 text-stone-300 flex justify-center">{icon}</div>}
    <p className="text-sm font-medium text-stone-700">{title}</p>
    {children && <p className="text-sm text-stone-500 mt-1 max-w-md mx-auto">{children}</p>}
    {action && <div className="mt-4 flex justify-center">{action}</div>}
  </div>
);

let openModalCount = 0;
let previousOverflow = '';

export const Modal = ({ open, onClose, title, children, footer, size = 'md' }: { open: boolean; onClose: () => void; title: ReactNode; children: ReactNode; footer?: ReactNode; size?: 'sm' | 'md' | 'lg' | 'xl' }) => {
  const { t } = useTranslation('common');
  const modalId = useId();
  useEffect(() => {
    if (!open) return;
    // Escape closes only the topmost dialog, not an editor below it.
    const handler = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || !isTopDialog(modalId)) return;
      e.stopImmediatePropagation();
      onClose();
    };
    document.addEventListener('keydown', handler);
    if (openModalCount === 0) {
      previousOverflow = document.body.style.overflow;
      document.body.style.overflow = 'hidden';
    }
    openModalCount++;
    return () => {
      document.removeEventListener('keydown', handler);
      openModalCount--;
      if (openModalCount === 0) document.body.style.overflow = previousOverflow;
    };
  }, [open, onClose, modalId]);
  if (!open) return null;
  const width = { sm: 'max-w-sm', md: 'max-w-lg', lg: 'max-w-2xl', xl: 'max-w-4xl' }[size];
  return (
    <div className="fixed inset-0 z-50 flex items-end sm:items-center justify-center sm:p-4" data-modal-id={modalId} role="dialog" aria-modal="true">
      <div className="absolute inset-0 bg-black/30 backdrop-blur-sm" onClick={onClose} />
      <div className={cn('confirm-dialog-panel relative bg-white w-full rounded-t-xl sm:rounded-xl shadow-2xl border border-stone-200 flex flex-col max-h-[92vh]', width)}>
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-stone-100">
          <h3 className="text-base font-semibold text-stone-900">{title}</h3>
          <IconButton label={t('close')} onClick={onClose}>
            <X size={18} />
          </IconButton>
        </div>
        <div className="px-5 py-4 overflow-y-auto">{children}</div>
        {footer && <div className="px-5 py-3 border-t border-stone-100 flex flex-wrap justify-end gap-2">{footer}</div>}
      </div>
    </div>
  );
};

export const Tabs = <T extends string>({ value, onChange, items }: { value: T; onChange: (v: T) => void; items: { value: T; label: ReactNode; count?: number }[] }) => (
  <div className="flex gap-1 border-b border-stone-200 mb-4 overflow-x-auto">
    {items.map((it) => (
      <button
        key={it.value}
        type="button"
        onClick={() => onChange(it.value)}
        className={cn(
          'px-3 py-2 text-sm -mb-px border-b-2 whitespace-nowrap transition-colors',
          value === it.value ? 'border-violet-600 text-violet-700 font-medium' : 'border-transparent text-stone-500 hover:text-stone-800',
        )}
      >
        {it.label}
        {it.count !== undefined && <span className="ml-1.5 text-xs text-stone-400">{it.count}</span>}
      </button>
    ))}
  </div>
);

export const Stat = ({ label, value, tone }: { label: ReactNode; value: ReactNode; tone?: Tone }) => (
  <div className={cn('rounded-lg border px-3 py-2', tone ? toneClasses[tone] : 'bg-white border-stone-200')}>
    <div className="text-xs opacity-80">{label}</div>
    <div className="text-lg font-semibold tabular-nums">{value}</div>
  </div>
);
