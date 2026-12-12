import Hls from 'hls.js';
import { containerMimeFromFileName } from './canBrowserPlayNative.js';

// Codec identifiers describe the input to the browser. The browser decides
// support, independently for direct playback and the HLS delivery path.
function videoIdentifier(stream) {
  if (stream.videoCodecString) return stream.videoCodecString;
  const name = stream.videoCodec?.toLowerCase();
  if (name === 'vp9') {
    const profile = stream.videoProfile?.match(/^(?:Profile )?([0-3])$/i)?.[1];
    const depth = stream.pixelFormat?.match(/(10|12)(?:le|be)$/)?.[1] || '08';
    if (profile && stream.videoLevel > 0) {
      return `vp09.0${profile}.${stream.videoLevel}.${depth}`;
    }
    return 'vp9';
  }
  // An absent decoder configuration must not be replaced by a guessed
  // low-profile, 8-bit codec string.
  if (['av1', 'h264', 'hevc'].includes(name)) return '';
  return name || '';
}

function audioIdentifier(stream) {
  const name = stream.audioCodec?.toLowerCase();
  if (name === 'aac') {
    // FFprobe builds without verbose profile names return numeric AVProfiles.
    const objectType = {
      Main: 1, LC: 2, SSR: 3, LTP: 4, 'HE-AAC': 5, 'HE-AACv2': 29,
      0: 1, 1: 2, 2: 3, 3: 4, 4: 5, 28: 29,
    }[stream.audioProfile];
    return objectType ? `mp4a.40.${objectType}` : '';
  }
  return ({ ac3: 'ac-3', eac3: 'ec-3', mp3: 'mp4a.6B' })[name] || name || '';
}

function mime(container, ...ids) {
  return `${container}; codecs="${ids.filter(Boolean).join(',')}"`;
}

function videoConfig(stream, contentType) {
  const [num, den = 1] = (stream.frameRate || '').split('/').map(Number);
  const framerate = num / den;
  const { width, height, videoBitrate: bitrate } = stream;
  if (!width || !height || !bitrate || !Number.isFinite(framerate) || framerate <= 0) return null;
  const config = { contentType, width, height, framerate, bitrate };
  if (stream.colorPrimaries === 'bt2020') config.colorGamut = 'rec2020';
  if (stream.colorTransfer === 'smpte2084') config.transferFunction = 'pq';
  if (stream.colorTransfer === 'arib-std-b67') config.transferFunction = 'hlg';
  return config;
}

function audioConfig(stream, contentType) {
  const config = { contentType };
  if (stream.channels > 0) config.channels = String(stream.channels);
  if (stream.sampleRate > 0) config.samplerate = stream.sampleRate;
  if (stream.audioBitrate > 0) config.bitrate = stream.audioBitrate;
  return config;
}

async function decodingSupport(type, track, config) {
  const capabilities = globalThis.navigator?.mediaCapabilities;
  if (!config || !capabilities?.decodingInfo) return null;
  let timeout;
  try {
    const result = await Promise.race([
      capabilities.decodingInfo({ type, [track]: config }),
      new Promise(resolve => { timeout = setTimeout(() => resolve(null), 1200); }),
    ]);
    return result?.supported ?? null;
  } catch {
    return null;
  } finally {
    clearTimeout(timeout);
  }
}

function accepts(test, contentType) {
  try {
    return test(contentType);
  } catch {
    return null;
  }
}

async function trackSupport(stream, type, track, container, identifier, test) {
  if (!identifier || !container) return null;
  const contentType = mime(container, identifier);
  const allowed = accepts(test, contentType);
  if (allowed === false) return false;
  const config = track === 'video' ? videoConfig(stream, contentType) : audioConfig(stream, contentType);
  const supported = await decodingSupport(type, track, config);
  if (supported === false && track === 'video' && (config?.transferFunction || config?.colorGamut)) {
    // HDR output can be unavailable on an SDR display even though the same
    // decoder can play the original bitstream. Keep the profile and depth.
    const decoder = { ...config };
    delete decoder.transferFunction;
    delete decoder.colorGamut;
    return (await decodingSupport(type, track, decoder)) === true;
  }
  return supported ?? allowed;
}

export async function negotiatePlayback({ stream, revision }, fileName, mimeType) {
  if (!stream?.hasVideo || !revision) return null;
  const element = document.createElement('video');
  const native = contentType => {
    const answer = element.canPlayType(contentType);
    return answer === 'maybe' ? null : answer === 'probably';
  };
  const mse = globalThis.ManagedMediaSource || globalThis.MediaSource || globalThis.WebKitMediaSource;
  const useMse = mse?.isTypeSupported && Hls.isSupported();
  const hlsType = useMse ? 'media-source' : 'file';
  const delivery = useMse ? value => mse.isTypeSupported(value) : native;
  const container = containerMimeFromFileName(fileName, mimeType);
  const video = videoIdentifier(stream);
  const audio = stream.hasAudio ? audioIdentifier(stream) : '';
  const sourceVideo = ['hev1', 'avc3'].includes(stream.videoTag)
    ? video.replace(/^(hvc1|avc1)/, stream.videoTag) : video;
  const [directVideo, directAudio, hlsVideo, hlsAudio] = await Promise.all([
    trackSupport(stream, 'file', 'video', container, sourceVideo, native),
    stream.hasAudio ? trackSupport(stream, 'file', 'audio', container.replace(/^video\//, 'audio/'), audio, native) : true,
    trackSupport(stream, hlsType, 'video', 'video/mp4', video, delivery),
    stream.hasAudio ? trackSupport(stream, hlsType, 'audio', 'audio/mp4', audio, delivery) : null,
  ]);
  const combined = container && sourceVideo && (!stream.hasAudio || audio)
    ? accepts(native, mime(container, sourceVideo, audio)) : null;
  const direct = [combined, directVideo, directAudio].includes(false) ? false
    : directVideo && directAudio && combined ? true : null;
  const support = { revision };
  if (hlsVideo !== null) support.video = hlsVideo;
  if (hlsAudio !== null) support.audio = hlsAudio;
  // Individually decodable tracks may still be rejected as a muxed pair.
  if (hlsVideo && hlsAudio && accepts(delivery, mime('video/mp4', video, audio)) === false) {
    support.audio = false;
  }
  if (hlsVideo && stream.hasAudio && support.audio === false
    && accepts(delivery, mime('video/mp4', video, 'mp4a.40.2')) === false) {
    support.video = false;
  }
  return { direct, support };
}
