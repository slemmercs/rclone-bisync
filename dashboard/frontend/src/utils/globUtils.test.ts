import { describe, it, expect } from 'vitest'
import { splitExcludePatterns } from './globUtils'

describe('splitExcludePatterns', () => {
  it('returns empty array for empty, null, or undefined input', () => {
    expect(splitExcludePatterns('')).toEqual([])
    expect(splitExcludePatterns(null as any)).toEqual([])
    expect(splitExcludePatterns(undefined as any)).toEqual([])
    expect(splitExcludePatterns('   \n\t  ')).toEqual([])
  })

  it('splits simple comma-delimited patterns', () => {
    const input = '.git/**, *.tmp, .DS_Store'
    expect(splitExcludePatterns(input)).toEqual(['.git/**', '*.tmp', '.DS_Store'])
  })

  it('splits newline-delimited patterns', () => {
    const input = 'node_modules/\n*.bak\n.cache/'
    expect(splitExcludePatterns(input)).toEqual(['node_modules/', '*.bak', '.cache/'])
  })

  it('splits mixed comma and newline delimited patterns', () => {
    const input = 'node_modules/,\n*.bak\r\n.cache/, *.tmp'
    expect(splitExcludePatterns(input)).toEqual(['node_modules/', '*.bak', '.cache/', '*.tmp'])
  })

  it('preserves commas inside brace expansion patterns (FINDING-FE-25)', () => {
    const input = '*.{jpg,png}, .git/**, *.{mp4,mkv,avi}, dir/{a,b,c}/**'
    expect(splitExcludePatterns(input)).toEqual([
      '*.{jpg,png}',
      '.git/**',
      '*.{mp4,mkv,avi}',
      'dir/{a,b,c}/**',
    ])
  })

  it('preserves nested curly braces with commas', () => {
    const input = 'dir/{a,{b,c}}/**, other/*.txt'
    expect(splitExcludePatterns(input)).toEqual([
      'dir/{a,{b,c}}/**',
      'other/*.txt',
    ])
  })

  it('handles escaped commas and escaped braces', () => {
    const input = 'file\\{with\\,comma\\}, normal_pattern, second\\,item'
    expect(splitExcludePatterns(input)).toEqual([
      'file\\{with\\,comma\\}',
      'normal_pattern',
      'second\\,item',
    ])
  })

  it('ignores redundant consecutive delimiters and whitespace', () => {
    const input = '  ,  *.tmp  , ,   *.bak ,   , '
    expect(splitExcludePatterns(input)).toEqual(['*.tmp', '*.bak'])
  })

  it('gracefully handles unclosed curly braces without crashing', () => {
    const input = '*.{jpg,png, *.tmp'
    expect(splitExcludePatterns(input)).toEqual(['*.{jpg,png, *.tmp'])
  })

  it('gracefully handles unmatched closing curly braces without underflowing depth', () => {
    const input = 'path}, *.{jpg,png}, after}'
    expect(splitExcludePatterns(input)).toEqual(['path}', '*.{jpg,png}', 'after}'])
  })
})
