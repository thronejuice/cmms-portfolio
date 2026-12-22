/** Everything is shown and typed in plant time (Asia/Bangkok, UTC+7, no DST). */
const TZ = "Asia/Bangkok";
export const fmtDateTime = (iso?: string) => (iso ? new Date(iso).toLocaleString("th-TH", { dateStyle: "short", timeStyle: "short", timeZone: TZ }) : "—");
/** ISO → value of <input type="datetime-local"> in plant time. */
export const toInput = (iso: string) => new Date(new Date(iso).getTime() + 7 * 3600_000).toISOString().slice(0, 16);
export const fromInput = (v: string) => new Date(`${v}:00+07:00`).toISOString();
export const addMin = (iso: string, m: number) => new Date(new Date(iso).getTime() + m * 60_000).toISOString();
/** YYYY-MM-DD in plant time. */
export const plantDay = (iso: string) => toInput(iso).slice(0, 10);
/** The moment a YYYY-MM-DD begins at the plant. */
export const dayStart = (day: string) => fromInput(`${day}T00:00`);
export const addDays = (day: string, n: number) => plantDay(addMin(dayStart(day), n * 1440));
