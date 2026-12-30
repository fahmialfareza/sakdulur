// Shapes returned by the Go API (apps/backend-go). Responses are wrapped as {status, data} or {status, message}.

import type { Locale } from "@/i18n/config";

export type TreeRole = "owner" | "editor" | "viewer";
export type Gender = "male" | "female" | "other" | "unknown";
export type LifeStatus = "alive" | "deceased";
export type DatePrecision = "day" | "month" | "year";
export type DateQualifier = "exact" | "about" | "before" | "after";
export type Religion = "islam" | "protestant" | "catholic" | "hindu" | "buddhist" | "confucian" | "other";

export interface User {
  _id: string;
  name: string;
  username?: string;
  email?: string;
  emailVerified: boolean;
  hasPassword: boolean;
  googleLinked: boolean;
  appleLinked?: boolean;
  /** Interface language chosen on the account; absent until the user picks one. */
  locale?: Locale;
  role: "admin" | "user";
}

export interface Tree {
  _id: string;
  name: string;
  branchScoped: boolean;
  /** Owner's switch for the AI assistant; assistantAvailable means the server has an AI provider. */
  assistantEnabled?: boolean;
  assistantAvailable?: boolean;
  role?: TreeRole;
  createdAt: string;
}

export interface AssistantTurn {
  role: "user" | "assistant";
  content: string;
}

/** A change the assistant proposes; nothing happens until the user applies it (lib/assistant-actions.ts). */
export interface AssistantAction {
  id: string;
  type: "add_person" | "update_person" | "add_relationship" | "add_family" | "rename_family";
  personId?: string;
  personName?: string;
  /** add_person / add_relationship: the person becomes relativeName's relation. */
  relativeId?: string;
  relativeName?: string;
  relation?: "parent" | "child" | "partner";
  /** The kind of that link: a ParentKind for parent/child, a PartnerStatus for partner. Missing = birth / married. */
  kind?: ParentKind | PartnerStatus;
  otherParentId?: string;
  otherParentName?: string;
  familyId?: string;
  familyName?: string;
  familyOldName?: string;
  fields?: AssistantPersonFields;
}

export interface AssistantPersonFields {
  name?: string;
  nickname?: string;
  gender?: Gender;
  status?: LifeStatus;
  birthDate?: string;
  birthDateQualifier?: DateQualifier;
  birthPlace?: string;
  deathDate?: string;
  deathDateQualifier?: DateQualifier;
  deathPlace?: string;
  address?: string;
  notes?: string;
  religion?: Religion | "";
}

export interface AssistantAnswer {
  answer: string;
  people: { id: string; name: string }[];
  model: string;
  actions: AssistantAction[];
}

export interface Me {
  user: User;
  trees: Tree[];
}

export interface TokenPair {
  accessToken: string;
  accessTokenExpiresAt: string;
  refreshToken?: string;
  user: User;
}

/** How a parent and child are related: kandung, angkat, tiri, asuh, wali, susuan. Missing = birth. */
export type ParentKind = "birth" | "adopted" | "step" | "foster" | "guardian" | "milk";
/** A couple's status: menikah, cerai, pisah, tunangan, pasangan (not married). Missing = married. */
export type PartnerStatus = "married" | "divorced" | "separated" | "engaged" | "partner";

/** Details of a relationship, the same on both people: kind for parents/children, the rest for partners. */
export interface RelationshipDetails {
  kind?: ParentKind;
  status?: PartnerStatus;
  startDate?: string;
  startDatePrecision?: DatePrecision;
  startDateQualifier?: DateQualifier;
  startPlace?: string;
  endDate?: string;
  endDatePrecision?: DatePrecision;
  endDateQualifier?: DateQualifier;
}

export interface Relationship extends RelationshipDetails {
  _id: string;
  from: string;
  to: string;
  type: "parent" | "child" | "spouse";
  order?: number;
  toDetails?: Person;
}

export interface Person {
  _id: string;
  treeId?: string;
  name: string;
  nickname?: string;
  address?: string;
  status: LifeStatus;
  gender: Gender;
  birthDate?: string;
  birthDatePrecision?: DatePrecision;
  birthDateQualifier?: DateQualifier;
  deathDate?: string;
  deathDatePrecision?: DatePrecision;
  religion?: Religion;
  /** "Anak ke-… dari … bersaudara", typed by hand. */
  birthOrder?: number;
  birthOrderTotal?: number;
  deathDateQualifier?: DateQualifier;
  birthPlace?: string;
  deathPlace?: string;
  notes?: string;
  phone?: string;
  photoUrl?: string;
  ownedBy: string[] | null;
  owners?: User[];
  /** Set when the person was copied from another tree; tree details only for members of that tree. */
  copiedFrom?: { treeId?: string; treeName?: string; personId?: string; canUpdate: boolean };
  relationships?: Relationship[];
}

export interface GraphPerson {
  _id: string;
  name: string;
  nickname?: string;
  gender: Gender;
  status: LifeStatus;
  birthDate?: string;
  birthDatePrecision?: DatePrecision;
  deathDate?: string;
  deathDatePrecision?: DatePrecision;
  religion?: Religion;
  /** "Anak ke-… dari … bersaudara", typed by hand. */
  birthOrder?: number;
  birthOrderTotal?: number;
  photoUrl?: string;
  canEdit: boolean;
}

export interface Graph {
  /** mePersonId: the person this member marked as themselves ("This is me"); "" when none. */
  tree: { _id: string; name: string; role: TreeRole; branchScoped: boolean; mePersonId?: string };
  people: GraphPerson[];
  unions: GraphUnion[];
  parentChild: GraphParentChild[];
}

export interface GraphUnion extends RelationshipDetails {
  _id: string;
  partners: [string, string];
}

export interface GraphParentChild {
  parent: string;
  child: string;
  order?: number;
  kind?: ParentKind;
}

export interface Family {
  _id: string;
  treeId?: string;
  name: string;
  person?: Person;
  ownedBy: string[];
}

export interface TreeMember {
  userId: string;
  name: string;
  username?: string;
  email?: string;
  role: TreeRole;
  joinedAt: string;
  /** The person in the tree this member marked as themselves, if any. */
  personId?: string;
}

export interface TreeInvite {
  _id: string;
  treeId: string;
  email: string;
  role: TreeRole;
  expiresAt: string;
  createdAt: string;
}

export interface TreeInviteLink {
  _id: string;
  treeId: string;
  role: "editor" | "viewer";
  uses: number;
  expiresAt: string;
  createdAt: string;
  createdBy?: string;
}

/** GET /api/invites/preview?token= */
export interface InvitePreview {
  kind: "email" | "link";
  treeName: string;
  invitedBy?: string;
  role: TreeRole;
  expiresAt: string;
}

export interface Session {
  _id: string;
  userAgent: string;
  ip: string;
  createdAt: string;
  lastUsedAt: string;
  current: boolean;
}

export interface Page<T> {
  items: T[];
  nextCursor: string | null;
}

/** "all" is the whole tree, related or not (no person needed). */
export type ImportScope = "descendants" | "ancestors" | "both" | "nearby" | "all";

export interface ImportRequest {
  sourceTreeId: string;
  personId?: string;
  scope: ImportScope;
  steps?: number;
  updateExisting?: boolean;
  dryRun?: boolean;
}

export interface ImportResult {
  people?: { _id: string; name: string; birthDate?: string; deathDate?: string; alreadyInTree: boolean }[];
  created: number;
  reused: number;
  updated: number;
  links: number;
  skipped: number;
  selected: number;
  rootId?: string;
  dryRun: boolean;
}

export interface DayCount {
  date: string;
  count: number;
}

export type AdminPeriod = "7d" | "1m" | "3m" | "6m" | "1y" | "all";

/** Created in the period, and in the same-length period before it (absent for all time). */
export interface PeriodCount {
  count: number;
  prior?: number;
}

/** GET /api/admin/overview?period= (platform admins only). */
export interface AdminOverview {
  generatedAt: string;
  period: { key: AdminPeriod; start: string; end: string; bucket: "day" | "week" | "month" };
  users: { total: number; verified: number; pending: number; google: number; apple: number; active1d: number; active7d: number; active30d: number };
  trees: { total: number; assistantEnabled: number; branchScoped: number };
  content: { people: number; families: number; relationships: number; photos: number };
  inPeriod: { users: PeriodCount; activeUsers: number; trees: PeriodCount; people: PeriodCount };
  signups: DayCount[];
  peopleAdded: DayCount[];
  recentUsers: { id: string; name: string; email?: string; username?: string; emailVerified: boolean; signIn: "google" | "apple" | "password"; trees: number; createdAt: string; lastActiveAt?: string }[];
  largestTrees: { id: string; name: string; people: number; members: number; assistant: boolean; createdAt: string }[];
  system: { database: string; redis: "ok" | "error" | "off"; email: boolean; google: boolean; apple: boolean; aiProviders: string[]; version?: string };
}

export type NotificationKind =
  | "tree_activity"
  | "member_joined"
  | "member_left"
  | "member_role_changed"
  | "member_removed"
  | "invite_received"
  | "birthday"
  | "death_anniversary";

/** An inbox item (GET /api/me/notifications). Names are as they were when it happened. */
export interface AppNotification {
  id: string;
  kind: NotificationKind;
  treeId?: string;
  data: {
    treeName?: string;
    actorName?: string;
    memberName?: string;
    personId?: string;
    personName?: string;
    role?: TreeRole;
    years?: number;
  };
  /** Changes grouped into one tree_activity item. */
  count: number;
  read: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface NotificationPage {
  items: AppNotification[];
  unread: number;
  /** Cursor for the next (older) page; empty at the end. */
  next: string;
}

export interface NotificationSettings {
  activity: boolean;
  membership: boolean;
  invites: boolean;
  reminders: boolean;
  /** IANA time zone the morning reminders follow. */
  timezone: string;
}
