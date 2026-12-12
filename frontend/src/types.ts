export type MemberRole = 'owner' | 'parent' | 'caregiver' | 'viewer';

export interface User {
  id: number;
  email: string;
  role: 'admin' | 'user';
  is_active: boolean;
  display_name?: string | null;
  locale?: string;
  created_at: string;
  updated_at: string;
}

export interface Family {
  id: number;
  name: string;
  timezone: string;
  currency: string;
  country: string;
  subdivision: string | null;
  llm_enabled: boolean;
  created_at: string;
  updated_at: string;
}

/** GET /auth/profile */
export interface Profile extends User {
  family: Family | null;
  member_role: MemberRole;
  capabilities: string[];
}

export interface FamilyMember {
  id: number;
  family_id: number;
  user_id: number;
  role: MemberRole;
  relationship: string | null;
  email: string;
  display_name: string | null;
  created_at: string;
}

export interface FamilyInvite {
  id: number;
  email: string;
  role: MemberRole;
  relationship: string | null;
  expires_at: string;
  created_at: string;
}

export interface Features {
  llm: boolean;
  llm_enabled: boolean;
  smtp: boolean;
  holidays: boolean;
  public_url: string;
}

export interface Person {
  id: number;
  family_id: number;
  name: string;
  description: string | null;
  is_child: boolean;
  created_by_user_id: number;
  creator?: { id: number; email: string };
  created_at: string;
  updated_at: string;
}

export interface Hashtag {
  id: number;
  name: string;
  created_at: string;
  created_by_user_id?: number;
  creator?: { email: string };
  usage_count?: number;
}

export interface Attachment {
  id: number;
  post_id: number;
  file_name: string;
  file_type: string;
  file_size: number;
  created_at: string;
}

export interface UserRef {
  id: number;
  email: string;
  display_name?: string | null;
}

export interface Comment {
  id: number;
  post_id: number;
  user: UserRef;
  text: string;
  created_at: string;
  updated_at: string;
}

export interface Post {
  id: number;
  user_id: number;
  user?: UserRef;
  date: string;
  text: string;
  hashtags: Hashtag[];
  persons: Person[];
  attachments: Attachment[];
  comments: Comment[];
  created_at: string;
  updated_at: string;
}

/** Stored file (GET responses of features that use the generic files table). */
export interface StoredFile {
  id: number;
  owner_type: string;
  owner_id: number | null;
  name: string;
  type: string;
  size: number;
  created_at: string;
}

export interface Notification {
  id: number;
  kind: string;
  title: string;
  body: string | null;
  link: string | null;
  read_at: string | null;
  created_at: string;
}

export interface PaginationMeta {
  page: number;
  pageSize: number;
  totalItems: number;
  totalPages: number;
}

export interface PaginatedResponse<T> {
  items: T[];
  pagination: PaginationMeta;
}

/** Display name of a user reference. */
export const userName = (u?: { email: string; display_name?: string | null } | null): string =>
  (u?.display_name && u.display_name.trim()) || u?.email || '';
