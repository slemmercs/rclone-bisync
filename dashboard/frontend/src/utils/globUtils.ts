/**
 * Glob pattern utilities for parsing and manipulating rclone filter / exclude patterns.
 */

/**
 * Splits a comma- or newline-delimited string of exclude patterns into an array
 * of trimmed, non-empty patterns.
 *
 * Preserves commas enclosed in curly braces (e.g. `*.{jpg,png}` or `docs/{2024,2025}/**`)
 * so that rclone brace expansion patterns are not fragmented into invalid globs.
 */
export function splitExcludePatterns(input: string | null | undefined): string[] {
  if (!input) return []

  const patterns: string[] = []
  let current = ''
  let braceDepth = 0

  for (let i = 0; i < input.length; i++) {
    const char = input[i]

    // Handle escape sequences (e.g. escaped comma `\,` or escaped brace `\{`)
    if (char === '\\' && i + 1 < input.length) {
      current += char + input[i + 1]
      i++
      continue
    }

    if (char === '{') {
      braceDepth++
      current += char
    } else if (char === '}') {
      if (braceDepth > 0) {
        braceDepth--
      }
      current += char
    } else if ((char === ',' || char === '\n' || char === '\r') && braceDepth === 0) {
      const trimmed = current.trim()
      if (trimmed) {
        patterns.push(trimmed)
      }
      current = ''
    } else {
      current += char
    }
  }

  const trimmed = current.trim()
  if (trimmed) {
    patterns.push(trimmed)
  }

  return patterns
}
