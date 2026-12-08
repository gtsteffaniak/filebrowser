/**
 * What the pitch shifter is built from. Shared by the page, which picks a profile for the media element,
 * and the AudioWorklet, which builds the DSP from it.
 *
 * TLDR: There's 2 profiles, one for audio and one for video, the audio one has more delay and is better optimized for music itself
 * while the video one is more optimized to not leave the video and audio out of sync, and can have a slightly worse quality.
 */

import { BandSplitPitchShifter, type BandSplitProfile } from "./bandSplitPitchShifter.ts";
import { MUSIC_PROFILE, VIDEO_PROFILE, WsolaPitchShifter, type WsolaProfile } from "./wsolaPitchShifter.ts";

export interface PitchShifterProfile {
  /** Bass and the rest through separate shifters. Without it the whole sound goes through `single` */
  bands?: BandSplitProfile;
  single: WsolaProfile;
}

/** What both kinds of shifter offer to the worklet */
export interface PitchShifterDsp {
  setRatio(ratio: number): void;
  reset(): void;
  process(input: ArrayLike<Float32Array>, output: ArrayLike<Float32Array>, length: number): void;
}

/**
 * Long grains for the bass, grains for the rest. The delay of about 175 ms it's not an issue without anything visual.
 * `single` is for a profile without bands
 */
export const MUSIC_SHIFTER: PitchShifterProfile = {
  bands: {
    crossoverHz: 150,
    // The bass band holds nothing above a few hundred Hz, so the splice search can take big steps
    low: { hopSeconds: 0.05, seekSeconds: 0.025, preEmphasis: 0, searchStrides: [16, 4, 1] },
    high: { hopSeconds: 0.03, seekSeconds: 0.015 },
  },
  single: MUSIC_PROFILE,
};

/** The same two bands with shorter grains. about 130 ms of delay near ratio 1 instead of 175 ms. It grows as the ratio drops */
export const VIDEO_SHIFTER: PitchShifterProfile = {
  bands: {
    crossoverHz: 150,
    low: { hopSeconds: 0.04, seekSeconds: 0.015, preEmphasis: 0, searchStrides: [8, 4, 1] },
    high: { hopSeconds: 0.025, seekSeconds: 0.012 },
  },
  single: VIDEO_PROFILE,
};

export function createPitchShifterDsp(sampleRate: number, channels: number, profile: PitchShifterProfile): PitchShifterDsp {
  return profile.bands
    ? new BandSplitPitchShifter(sampleRate, channels, profile.bands)
    : new WsolaPitchShifter(sampleRate, channels, profile.single);
}
