/** The colour of an environment's dot, guessed from its name: production stands out. */
export type EnvTone = 'prod' | 'staging' | 'local' | 'other';

export function envTone(name: string): EnvTone {
  const n = name.toLowerCase();
  if (/pr[ée]-?prod|stag|uat|rec(ette)?\b|qa\b|test/.test(n)) {
    return 'staging';
  }
  if (/prod|prd|live/.test(n)) {
    return 'prod';
  }
  if (/local|dev/.test(n)) {
    return 'local';
  }
  return 'other';
}
