export interface MovieUrlInfo {
  episode: string;
  link: string;
}

export interface PlayLine {
  id: string;
  sourceId?: string;
  name: string;
  rawName?: string;
  webPlayable?: boolean;
  linkList: MovieUrlInfo[];
}

export interface FilmDrawerProps {
  open: boolean;
  filmId?: number | null;
  defaultCid?: number;
  onClose: () => void;
  onSuccess: () => void;
  onRefreshList?: () => void;
  onEditExistingFilm?: (mid: number) => void;
}
