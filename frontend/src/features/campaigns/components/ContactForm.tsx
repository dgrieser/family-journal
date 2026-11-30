import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus, Star, X } from 'lucide-react';
import { Button, Field, IconButton, Input, SectionTitle, Select, Textarea } from '../../../ui';
import { cn } from '../../../lib/cn';
import type { ContactInput } from '../types';
import { CONTACT_KINDS } from '../types';
import { HoursEditor } from './HoursEditor';

/** Form fields of a contact. Controlled: value and onChange carry the whole contact. */
export const ContactForm = ({ value, onChange }: { value: ContactInput; onChange: (c: ContactInput) => void }) => {
  const { t } = useTranslation('campaigns');
  const [showOpening, setShowOpening] = useState(() => value.hours.some((h) => h.kind === 'opening'));
  const [showMore, setShowMore] = useState(() => !!(value.organization || value.country || value.notes));
  const set = (patch: Partial<ContactInput>) => onChange({ ...value, ...patch });

  return (
    <div className="space-y-5">
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t('contact_name')} className="sm:col-span-2">
          <Input value={value.name} onChange={(e) => set({ name: e.target.value })} required autoFocus placeholder={t('contact_name_placeholder')} />
        </Field>
        <Field label={t('contact_specialty')}>
          <Input value={value.specialty} onChange={(e) => set({ specialty: e.target.value })} placeholder={t('contact_specialty_placeholder')} />
        </Field>
        <Field label={t('contact_kind')}>
          <Select value={value.kind} onChange={(e) => set({ kind: e.target.value as ContactInput['kind'] })}>
            {CONTACT_KINDS.map((k) => (
              <option key={k} value={k}>
                {t(`kind_${k}`)}
              </option>
            ))}
          </Select>
        </Field>
      </div>

      <div>
        <SectionTitle>{t('contact_phones')}</SectionTitle>
        <div className="space-y-2">
          {value.phones.map((p, i) => (
            <div key={i} className="flex items-center gap-2">
              <button
                type="button"
                title={t('phone_primary')}
                aria-label={t('phone_primary')}
                aria-pressed={p.is_primary}
                onClick={() => set({ phones: value.phones.map((x, j) => ({ ...x, is_primary: i === j })) })}
                className={cn('p-2 rounded-md shrink-0', p.is_primary ? 'text-amber-500' : 'text-stone-300 hover:text-stone-500')}
              >
                <Star size={18} fill={p.is_primary ? 'currentColor' : 'none'} />
              </button>
              <Input
                type="tel"
                inputMode="tel"
                className="flex-1 min-w-0"
                value={p.number}
                placeholder={t('phone_number')}
                onChange={(e) => set({ phones: value.phones.map((x, j) => (i === j ? { ...x, number: e.target.value } : x)) })}
              />
              <Input
                className="w-24 sm:w-32"
                value={p.label}
                placeholder={t('label')}
                onChange={(e) => set({ phones: value.phones.map((x, j) => (i === j ? { ...x, label: e.target.value } : x)) })}
              />
              <IconButton label={t('remove')} onClick={() => set({ phones: value.phones.filter((_, j) => j !== i) })}>
                <X size={16} />
              </IconButton>
            </div>
          ))}
          <Button variant="ghost" size="sm" icon={<Plus size={14} />} onClick={() => set({ phones: [...value.phones, { label: '', number: '', is_primary: value.phones.length === 0 }] })}>
            {t('phone_add')}
          </Button>
        </div>
      </div>

      <div>
        <SectionTitle>{t('contact_emails')}</SectionTitle>
        <div className="space-y-2">
          {value.emails.map((e, i) => (
            <div key={i} className="flex items-center gap-2">
              <Input
                type="email"
                inputMode="email"
                className="flex-1 min-w-0"
                value={e.email}
                placeholder="praxis@example.de"
                onChange={(ev) => set({ emails: value.emails.map((x, j) => (i === j ? { ...x, email: ev.target.value } : x)) })}
              />
              <Input
                className="w-24 sm:w-32"
                value={e.label}
                placeholder={t('label')}
                onChange={(ev) => set({ emails: value.emails.map((x, j) => (i === j ? { ...x, label: ev.target.value } : x)) })}
              />
              <IconButton label={t('remove')} onClick={() => set({ emails: value.emails.filter((_, j) => j !== i) })}>
                <X size={16} />
              </IconButton>
            </div>
          ))}
          <Button variant="ghost" size="sm" icon={<Plus size={14} />} onClick={() => set({ emails: [...value.emails, { label: '', email: '' }] })}>
            {t('email_add')}
          </Button>
        </div>
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t('contact_website')} className="sm:col-span-2">
          <Input type="url" inputMode="url" value={value.website} onChange={(e) => set({ website: e.target.value })} placeholder="www.praxis.de" />
        </Field>
        <Field label={t('contact_street')} className="sm:col-span-2">
          <Input value={value.street} onChange={(e) => set({ street: e.target.value })} autoComplete="off" />
        </Field>
        <Field label={t('contact_postal_code')}>
          <Input value={value.postal_code} inputMode="numeric" onChange={(e) => set({ postal_code: e.target.value })} />
        </Field>
        <Field label={t('contact_city')}>
          <Input value={value.city} onChange={(e) => set({ city: e.target.value })} />
        </Field>
      </div>

      <div>
        <SectionTitle>{t('hours_phone')}</SectionTitle>
        <p className="text-xs text-stone-500 mb-2">{t('hours_phone_hint')}</p>
        <HoursEditor kind="phone" value={value.hours} onChange={(hours) => set({ hours })} />
      </div>

      {showOpening ? (
        <div>
          <SectionTitle>{t('hours_opening')}</SectionTitle>
          <HoursEditor kind="opening" value={value.hours} onChange={(hours) => set({ hours })} />
        </div>
      ) : (
        <Button variant="ghost" size="sm" icon={<Plus size={14} />} onClick={() => setShowOpening(true)}>
          {t('hours_opening_add')}
        </Button>
      )}

      {showMore ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t('contact_organization')}>
            <Input value={value.organization} onChange={(e) => set({ organization: e.target.value })} />
          </Field>
          <Field label={t('contact_country')}>
            <Input value={value.country} onChange={(e) => set({ country: e.target.value })} />
          </Field>
          <Field label={t('contact_notes')} className="sm:col-span-2">
            <Textarea value={value.notes} onChange={(e) => set({ notes: e.target.value })} />
          </Field>
        </div>
      ) : (
        <Button variant="ghost" size="sm" icon={<Plus size={14} />} onClick={() => setShowMore(true)}>
          {t('contact_more_fields')}
        </Button>
      )}
    </div>
  );
};
