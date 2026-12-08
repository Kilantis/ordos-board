/** Shared English formatting for durations, dates and file sizes. */

/** Format a duration in seconds using up to two units. */
export function formatDuration(seconds: number): string {
  if (seconds < 60) {
    return `${Math.round(seconds)}s`;
  }
  if (seconds < 3600) {
    return `${Math.floor(seconds / 60)}m ${pad(Math.floor(seconds % 60))}s`;
  }
  if (seconds < 48 * 3600) {
    return `${Math.floor(seconds / 3600)}h ${pad(Math.floor((seconds % 3600) / 60))}m`;
  }
  return `${Math.floor(seconds / 86400)}d ${pad(Math.floor((seconds % 86400) / 3600))}h`;
}

/** Elapsed whole seconds, clamped to zero for future timestamps. */
export function secondsSince(at: string): number {
  return Math.max(0, Math.round((Date.now() - Date.parse(at)) / 1000));
}

/** Format elapsed time since a timestamp. */
export function formatElapsed(at: string): string {
  return formatDuration(secondsSince(at));
}

/** Compact relative time, such as 5m ago. */
export function formatRelativeTime(at: string): string {
  const elapsedSeconds = secondsSince(at);
  if (elapsedSeconds < 60) {
    return `${elapsedSeconds}s ago`;
  }
  if (elapsedSeconds < 3600) {
    return `${Math.floor(elapsedSeconds / 60)}m ago`;
  }
  if (elapsedSeconds < 86400) {
    return `${Math.floor(elapsedSeconds / 3600)}h ago`;
  }
  return `${Math.floor(elapsedSeconds / 86400)}d ago`;
}

/** Relative time with full unit names, such as 5 minutes ago. */
export function formatRelativeDate(at: string): string {
  const elapsedSeconds = secondsSince(at);
  if (elapsedSeconds < 60) {
    return "just now";
  }
  if (elapsedSeconds < 3600) {
    return counted(Math.floor(elapsedSeconds / 60), "minute");
  }
  if (elapsedSeconds < 86400) {
    return counted(Math.floor(elapsedSeconds / 3600), "hour");
  }
  if (elapsedSeconds < 2 * 86400) {
    return "yesterday";
  }
  return counted(Math.floor(elapsedSeconds / 86400), "day");
}

function counted(many: number, unit: string): string {
  return `${many} ${unit}${many === 1 ? "" : "s"} ago`;
}

/** Local time, including the day for older timestamps. */
export function formatTime(at: string): string {
  const moment = new Date(Date.parse(at));
  const time = `${pad(moment.getHours())}:${pad(moment.getMinutes())}`;
  const days = Math.floor((startOf(new Date()) - startOf(moment)) / 86400000);
  if (days <= 0) {
    return time;
  }
  if (days === 1) {
    return `yesterday ${time}`;
  }
  return `${moment.getDate()} ${months[moment.getMonth()]} · ${time}`;
}

/** Calendar day represented at UTC midnight, independent of DST changes. */
function startOf(moment: Date): number {
  return Date.UTC(moment.getFullYear(), moment.getMonth(), moment.getDate());
}

const months = [
  "Jan",
  "Feb",
  "Mar",
  "Apr",
  "May",
  "Jun",
  "Jul",
  "Aug",
  "Sep",
  "Oct",
  "Nov",
  "Dec",
];

/** Approximate file size for attachment labels. */
export function formatBytes(bytes: number): string {
  if (bytes < 1024) {
    return `${bytes} b`;
  }
  if (bytes < 1024 * 1024) {
    return `${Math.round(bytes / 1024)} kb`;
  }
  return `${(bytes / (1024 * 1024)).toFixed(1)} mb`;
}

/** Pad single-digit values with a leading zero. */
function pad(number: number): string {
  return number < 10 ? `0${number}` : String(number);
}
