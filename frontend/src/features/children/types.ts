export type RecordType = 'diagnosis' | 'medication' | 'allergy' | 'vaccination' | 'size' | 'emergency_contact' | 'doctor' | 'therapy';

export interface ChildSummary {
  id: number;
  name: string;
  birth_date: string | null;
  care_level: number | null;
  school_or_kita: string | null;
  class_name: string | null;
}

export interface ChildProfile {
  birth_date: string | null;
  care_level: number | null;
  care_level_since: string | null;
  insurance_provider: string | null;
  insurance_number: string | null;
  school_or_kita: string | null;
  class_name: string | null;
  notes: string | null;
}

export interface ProfileView {
  child: { id: number; name: string };
  profile: ChildProfile;
  /** Emergency access only (caregivers). */
  restricted: boolean;
}

/** Record payload; the keys depend on the record type (see FIELDS). */
export type RecordData = Record<string, string | number | null | undefined>;

export interface ChildRecord {
  id: number;
  person_id: number;
  type: RecordType;
  data: RecordData;
  valid_from: string | null;
  valid_to: string | null;
  contact_id: number | null;
  created_at: string;
  updated_at: string;
}

export interface RecordPayload {
  type: RecordType;
  data: RecordData;
  valid_from?: string | null;
  valid_to?: string | null;
  contact_id?: number | null;
  create_post?: boolean;
}

/** Contact from the contact book (GET /contacts). */
export interface BookContact {
  id: number;
  name: string;
  specialty?: string | null;
  city?: string | null;
  phones?: { number: string; label?: string | null; is_primary?: boolean }[];
  emails?: { email: string }[];
}
