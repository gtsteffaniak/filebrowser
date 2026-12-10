import { getSubtitleContent, getSubtitleWindow } from '@/api/media.ts';
import { convertToVTT, getSubtitleFormatExtension } from '@/utils/subtitles.js';

// Keep in step with SubtitleWindowSeconds in the backend.
const windowSeconds = 12;
const retryDelay = 2000;

function timestamp(value) {
  return value.split(':').reduce((seconds, field) => seconds * 60 + Number(field), 0);
}

export function parseSubtitleCues(vtt) {
  const cues = [];
  for (const block of vtt.replace(/\r/g, '').split(/\n\n+/)) {
    const lines = block.split('\n');
    const timingIndex = lines.findIndex((line) => line.includes(' --> '));
    if (timingIndex < 0 || !/^\d/.test(lines[timingIndex])) continue;
    const [from, toAndSettings] = lines[timingIndex].split(' --> ');
    const [to, ...settings] = toAndSettings.trim().split(/\s+/);
    const start = timestamp(from);
    const end = timestamp(to);
    if (!Number.isFinite(start) || !Number.isFinite(end) || end <= start) continue;
    cues.push({ start, end, text: lines.slice(timingIndex + 1).join('\n'), settings });
  }
  return cues;
}

function applySettings(cue, settings) {
  for (const setting of settings) {
    const [name, value] = setting.split(':');
    switch (name) {
      case 'align':
      case 'vertical':
        if (value) cue[name] = value;
        break;
      case 'size':
      case 'position':
        if (value?.split(',')[0].endsWith('%')) cue[name] = Number.parseFloat(value);
        break;
      case 'line':
        if (value === 'auto' || !value) break;
        cue.snapToLines = !value.split(',')[0].endsWith('%');
        cue.line = Number.parseFloat(value);
        break;
    }
  }
}

export class SubtitlePlayback {
  constructor(source, path) {
    this.source = source;
    this.path = path;
    this.urls = Object.create(null);
    this.loaded = new Set();
    this.cues = new Map();
    this.pending = null;
    this.selection = null;
    this.retryTimer = null;
    this.latestUpdate = null;
  }

  update({ subtitle, track, awaitingPlayback, time, duration, seek }) {
    const embedded = !!subtitle?.embedded;
    const key = subtitle && (!embedded || !awaitingPlayback)
      ? JSON.stringify([subtitle.name, embedded]) : null;
    if (this.selection !== key || (embedded && (seek || (this.track && this.track !== track)))) {
      this.reset();
      this.selection = key;
    }
    this.latestUpdate = key ? { subtitle, track, awaitingPlayback, time, duration } : null;
    if (!key || this.pending || this.retryTimer !== null) return;

    if (!embedded) {
      if (!this.urls[subtitle.name]) {
        this.request(async (signal) => {
          const content = await getSubtitleContent(this.source, this.path, subtitle.name, subtitle.embedded);
          if (!content || signal.aborted) return;
          const vtt = content.startsWith('WEBVTT') ? content
            : convertToVTT(getSubtitleFormatExtension(subtitle.name), content);
          this.urls[subtitle.name] = URL.createObjectURL(new Blob([vtt], { type: 'text/vtt' }));
        });
      }
      return;
    }
    if (!track || !Number.isFinite(time) || time < 0) return;
    this.track = track;

    // In normal playback, retain a cue across the window boundary until it ends.
    for (const [id, cue] of this.cues) {
      if (cue.endTime >= time - windowSeconds) continue;
      track.removeCue(cue);
      this.cues.delete(id);
    }
    const current = Math.floor(time / windowSeconds) * windowSeconds;
    const windowStart = this.loaded.has(current) ? current + windowSeconds : current;
    if (this.loaded.has(windowStart) || (Number.isFinite(duration) && windowStart >= duration)) return;

    this.request(async (signal) => {
      const vtt = await getSubtitleWindow(this.source, this.path, subtitle.name, windowStart, signal);
      if (signal.aborted) return;
      for (const { start, end, text, settings } of parseSubtitleCues(vtt)) {
        const id = JSON.stringify([start, end, text, settings]);
        if (this.cues.has(id)) continue;
        const cue = new VTTCue(start, end, text);
        try {
          applySettings(cue, settings);
        } catch {
          // A malformed optional WebVTT setting must not suppress the cue.
        }
        track.addCue(cue);
        this.cues.set(id, cue);
      }
      this.loaded.add(windowStart);
    });
  }

  request(load) {
    const request = new AbortController();
    this.pending = request;
    void load(request.signal).catch(() => {
      if (request.signal.aborted || this.pending !== request) return;
      this.retryTimer = setTimeout(() => {
        this.retryTimer = null;
        if (this.latestUpdate) this.update(this.latestUpdate);
      }, retryDelay);
    }).finally(() => {
      if (this.pending === request) this.pending = null;
    });
  }

  reset() {
    this.pending?.abort();
    this.pending = null;
    if (this.retryTimer !== null) clearTimeout(this.retryTimer);
    this.retryTimer = null;
    this.latestUpdate = null;
    for (const cue of this.cues.values()) this.track?.removeCue(cue);
    this.cues.clear();
    this.loaded.clear();
    this.track = null;
    for (const url of Object.values(this.urls)) {
      URL.revokeObjectURL(url);
    }
    this.urls = Object.create(null);
  }

  dispose() {
    this.reset();
    this.selection = null;
  }
}
