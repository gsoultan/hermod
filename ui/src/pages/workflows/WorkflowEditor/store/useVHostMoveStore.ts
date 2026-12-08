import { create } from 'zustand';
import type { MovePlan } from '@/lib/vhostMove';

/**
 * The person's choices about a pending vhost move, between the plan in Flow
 * settings and the save that carries it out.
 */
interface VHostMoveState {
  /** Secrets whose old vhost's copy is kept although nothing there reads it. */
  keep: string[];
  /** The plan of a save the server refused, shown as a list until closed. */
  refused: MovePlan | null;
  toggleKeep: (name: string) => void;
  setRefused: (plan: MovePlan | null) => void;
  reset: () => void;
}

export const useVHostMoveStore = create<VHostMoveState>((set) => ({
  keep: [],
  refused: null,
  toggleKeep: (name) => set((s) => ({
    keep: s.keep.includes(name) ? s.keep.filter((n) => n !== name) : [...s.keep, name],
  })),
  setRefused: (refused) => set({ refused }),
  reset: () => set({ keep: [], refused: null }),
}));
