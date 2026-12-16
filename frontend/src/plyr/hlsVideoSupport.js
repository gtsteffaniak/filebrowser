import Hls from 'hls.js';
import { probeHlsVideo } from '@/api/transcode.js';

// Only negotiate on the MSE path where the player can recover a rejected copy.
// Native previews, H.264 and bitrate-limited profiles keep their existing path.
export function canNegotiateVideo(mode, codec) {
  return mode === 'quality' && ['hevc', 'h265', 'av1', 'vp9'].includes(codec?.toLowerCase())
    && Boolean(globalThis.MediaSource?.isTypeSupported) && Hls.isSupported();
}

export async function supportedVideoRevision(request) {
  try {
    const { codec, revision } = await probeHlsVideo(request);
    if (!codec || !revision) return undefined;
    // Require support for the video and the AAC output of the copy pipeline.
    const accepts = codecs => MediaSource.isTypeSupported(`video/mp4; codecs="${codecs}"`);
    if (accepts(codec) && accepts(`${codec},mp4a.40.2`)) return revision;
  } catch {
    // Missing API, timeout or inconclusive support keeps the existing planner.
  }
  return undefined;
}
