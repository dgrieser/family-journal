import { useTranslation } from 'react-i18next';
import { Clock, Globe, Mail, MapPin, Phone } from 'lucide-react';
import type { Contact } from '../types';
import { addressLine, mapsHref, summarizeHours, telHref, websiteHref, websiteLabel } from '../utils';

const rowClass = 'flex items-center gap-3 rounded-md px-2 py-2.5 min-h-[44px] hover:bg-stone-50 text-sm text-stone-800';

/** Phones (tel:), emails (mailto:), website, address (map search) and hours of a contact. */
export const ContactDetails = ({ contact }: { contact: Contact }) => {
  const { t } = useTranslation('campaigns');
  const dayNames = t('weekdays_short').split(',');
  const phoneHours = summarizeHours(contact.hours, 'phone', dayNames);
  const openingHours = summarizeHours(contact.hours, 'opening', dayNames);
  const address = addressLine(contact);
  return (
    <div className="space-y-0.5">
      {contact.phones.map((p) => (
        <a key={p.id ?? p.number} href={telHref(p.number)} className={rowClass}>
          <Phone size={16} className="text-emerald-600 shrink-0" />
          <span className="font-medium">{p.number}</span>
          {p.label && <span className="text-xs text-stone-500">{p.label}</span>}
          {p.is_primary && contact.phones.length > 1 && <span className="text-xs text-amber-600">{t('phone_primary')}</span>}
        </a>
      ))}
      {contact.emails.map((e) => (
        <a key={e.id ?? e.email} href={`mailto:${e.email}`} className={rowClass}>
          <Mail size={16} className="text-sky-600 shrink-0" />
          <span className="break-all">{e.email}</span>
          {e.label && <span className="text-xs text-stone-500">{e.label}</span>}
        </a>
      ))}
      {contact.website && (
        <a href={websiteHref(contact.website)} target="_blank" rel="noopener noreferrer" className={rowClass}>
          <Globe size={16} className="text-violet-600 shrink-0" />
          <span className="break-all">{websiteLabel(contact.website)}</span>
        </a>
      )}
      {address && (
        <a href={mapsHref(contact)} target="_blank" rel="noopener noreferrer" className={rowClass}>
          <MapPin size={16} className="text-red-500 shrink-0" />
          <span>{address}</span>
        </a>
      )}
      {(phoneHours || openingHours) && (
        <div className="flex items-start gap-3 px-2 py-2.5 text-sm text-stone-700">
          <Clock size={16} className="text-stone-400 shrink-0 mt-0.5" />
          <div className="space-y-0.5">
            {phoneHours && (
              <div>
                <span className="text-stone-500">{t('hours_phone')}:</span> {phoneHours}
              </div>
            )}
            {openingHours && (
              <div>
                <span className="text-stone-500">{t('hours_opening')}:</span> {openingHours}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
};
