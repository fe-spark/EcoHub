import type { FilmOption } from "@/app/manage/banners/view/types";

export function mapFilmOptions(rawList: any[], sourceId: string): FilmOption[] {
  return rawList.map((item: any) => ({
    id: Number(item.mid || item.ID || item.id || 0),
    sourceId,
    name: item.name || "",
    cName: item.cName || "",
    year: item.year && Number(item.year) > 0 ? String(item.year) : item.year || "",
    remarks: item.remarks || "",
    picture: item.picture || "",
    pictureSlide: item.pictureSlide || "",
    area: item.area || "",
    director: item.director || "",
    actor: item.actor || "",
    score: Number(item.score) || 0,
    hits: Number(item.hits) || 0,
    lineCount: Number(item.lineCount) || 0,
    episodeSummary: item.episodeSummary || "",
    label: item.name || "",
    value: Number(item.mid || item.ID || item.id || 0),
  }));
}
