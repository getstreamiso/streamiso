// The answers of the catalog's API (docs/API.md), as the pages use them.

export type Kind = "dvd" | "cd";

/** "bluray" for a Blu-ray image (its kind is "dvd": it plays the same way), else null. */
export type Format = "bluray" | null;

/** Where a disc was left. */
export interface Resume {
  time: number;
  pct: number | null;
  /** CDs: the track (from 1) and the time in it. */
  track?: number;
  track_time?: number;
}

/** The user's own edits of a disc. */
export interface Edits {
  title?: string;
  sort_title?: string;
  year?: number;
  genres?: string[];
  synopsis?: string;
  season?: number;
  disc?: number;
  watched?: boolean;
  cover_fill?: boolean;
}

/** What was found for a disc, before the user's edits. */
export interface AutoInfo {
  /** Without the season and disc written in the name ("Friends S01 D2" → "Friends"). */
  title: string;
  year: number | null;
  genres: string[];
  synopsis: string;
  /** Read from the name, the file name or the volume label; null when none says. */
  season?: number | null;
  disc?: number | null;
}

export interface Disc {
  id: string;
  kind: Kind;
  format?: Format;
  artist: string;
  track_count: number;
  duration: number | null;
  title: string;
  sort_title: string;
  year: number | null;
  genres: string[];
  synopsis: string;
  watched: boolean;
  /** One of the user's favorites. */
  favorite: boolean;
  /** The names of the libraries whose folders hold it. */
  libraries: string[];
  cover_fill: boolean;
  resume: Resume | null;
  tmdb_series: number | null;
  season: number | null;
  disc: number | null;
  rating: number | null;
  /** The disc page's extras, from TMDB: the backdrop and logo (addresses), the trailer (a YouTube key), the age
   * rating, the runtime (minutes) and the tagline. */
  backdrop: string | null;
  logo: string | null;
  trailer: string | null;
  age_rating: string | null;
  runtime: number | null;
  tagline: string;
  label: string;
  size: number;
  rel: string;
  added: number;
  cover_v: number;
  custom_cover: boolean;
  custom: Edits;
  auto: AutoInfo;
}

/** One of the people of a film or series (TMDB's credits). */
export interface PersonRef {
  id: number;
  name: string;
  role: string; // the character, for the cast
  kind: "director" | "creator" | "cast";
  photo: string | null;
}

/** GET /api/person/<id>: a person's page. */
export interface PersonAnswer {
  id: number;
  name: string;
  biography: string;
  birthday: string | null;
  deathday: string | null;
  place_of_birth: string | null;
  department: string | null;
  imdb_id: string | null;
  photo: string | null;
  discs: { id: string; role: string; kind: PersonRef["kind"] }[];
}

/** GET /api/disc/<id>: the disc page. */
export interface DiscDetail extends Disc {
  tracks?: Track[];
  people?: PersonRef[];
  /** A DVD image's titles, as its IFO files say: absent for a Blu-ray, a CD or an image that cannot be read. */
  dvd?: {
    titles: DVDTitle[];
    main: number;
    episodes: DVDEpisodes | null;
    /** the chapters' stills made ("t<title>c<chapter>" -> address), and how many are still to make */
    thumbs: Record<string, string>;
    thumbs_pending: number;
    /** the languages the disc has its menus in */
    menu_languages: string[];
  };
  /** a DVD's: the languages the user chose for it ("": none), and the settings' that apply then ("": the disc decides) */
  langs?: DiscLangs;
  default_langs?: DiscLangs;
}

/** The menu, audio and subtitle languages a DVD opens with, as codes ("pt"); subtitles may be "off". */
export interface DiscLangs {
  menu: string;
  audio: string;
  subtitles: string;
}

export interface DVDTitle {
  n: number;
  duration: number; // seconds
  chapters: number[]; // where each chapter starts, in seconds
  angles: number;
  video: { codec: string; standard: string; aspect: string; width: number; height: number };
  audio: { codec: string; channels: number; lang: string; kind: string }[];
  subtitles: { lang: string; kind: string }[];
  /** why it looks like an easter egg: "unreferenced", "hidden_button", or "" */
  egg: string;
}

/** A series disc's episodes (null for a film). */
export interface DVDEpisodes {
  list: { title: number; episode: number; duration: number; name: string; overview: string }[];
  play_all: number; // the title that plays them all, 0 for none
  season: { n: number; name: string }[]; // the season's episodes on TMDB
  by_hand: boolean;
}

/** Where to open a DVD instead of where it was left: a title (from 1), and a chapter of it (from 1). */
export interface StartAt {
  title: number;
  chapter?: number;
}

export interface LibraryAnswer {
  discs: Disc[];
  genres: string[];
  genre_aliases: Record<string, string>;
  folders: string[]; // the libraries' folders; none while no library is set
  /** The libraries, in the order of the settings: a tab each. */
  libraries: { name: string; kind: "video" | "music"; icon: string }[];
  tmdb: boolean;
  /** A contact for MusicBrainz is set: CDs can be searched for ("Search as"). */
  musicbrainz: boolean;
  playing: string | null;
}

export interface Track {
  n: number;
  title: string;
  artist: string;
  start: number;
  length: number | null;
}

/** What is open: the "player" of GET /api/sessions/<id> (and GET /api/player, before). */
export interface PlayerInfo {
  url: string;
  title: string | null;
  id: string | null;
  kind: Kind;
  format?: Format;
  resume?: boolean;
  resume_at?: number | null;
  artist?: string;
  tracks?: Track[];
  cover?: string;
  /** For the splash screen: the name, year, season and disc as the library shows them. */
  name?: string;
  year?: number | null;
  season?: number | null;
  disc?: number | null;
  cover_fill?: boolean;
  backdrop?: string | null;
  logo?: string | null;
}

export interface TrackChoice {
  id: number;
  name: string;
  selected: boolean;
}

/** GET /api/sessions/<id>/status (and /api/player/status, before). */
/** A disc menu, as the API names it ("popup": a Blu-ray's pop-up menu). */
export type DVDMenuId = "title" | "root" | "chapters" | "audio" | "subtitles" | "angle" | "popup";

export interface PlayerStatus {
  state: string;
  time?: number | null;
  length?: number | null;
  volume?: number | null;
  chapter?: number | null;
  title?: number | null;
  audio?: TrackChoice[];
  subtitles?: TrackChoice[];
  /** The disc's menus that can be opened now (see docs/API.md) */
  menus?: DVDMenuId[];
  /** CDs */
  kind?: Kind;
  track?: number;
  tracks?: number;
  abs?: number;
}

export interface PosterMatch {
  tmdb_kind: "movie" | "tv";
  tmdb_id: number;
  title: string;
  year: string;
  poster_path: string;
}

/** One of what "Search as" finds: a TMDB film or series (a DVD), or a MusicBrainz album (a CD). */
export interface Match {
  title: string;
  year: string;
  tmdb_kind?: "movie" | "tv";
  tmdb_id?: number;
  poster_path?: string;
  overview?: string;
  mbid?: string;
  artist?: string;
  /** An album's cover, a full URL; a film's poster is thumb_url + poster_path. */
  thumb?: string;
}

/** GET /api/disc/<id>/matches */
export interface MatchesAnswer {
  query: string;
  matches: Match[];
  thumb_url: string;
}

export interface PosterChoices {
  query: string;
  current: (Omit<PosterMatch, "year"> & { year: string; season: number | null; posters: string[] }) | null;
  matches: PosterMatch[];
  thumb_url: string;
  covered: boolean;
}
