import { describe, expect, it } from 'vitest'
import { parseReleaseNotes } from '@/pages/system/releaseNotes'

// The Updates page showed GitHub's generated notes as raw text: "## What's
// Changed", "* " bullets and whole pull request URLs. They are read into
// headings and items, each change keeping its pull request as a short link.
describe('parseReleaseNotes', () => {
  it('turns GitHub generated notes into headings and items with a short PR link', () => {
    const notes = [
      "## What's Changed",
      '* Let a flow whose vhost promotes nowhere be connected from Promote by @gsoultan in https://github.com/gsoultan/hermod/pull/506',
      '- Fix the flow page header by @gsoultan in https://github.com/gsoultan/hermod/pull/508',
      '',
      '**Full Changelog**: https://github.com/gsoultan/hermod/compare/v1.30.0...v1.30.1',
    ].join('\n')
    expect(parseReleaseNotes(notes)).toEqual([
      { kind: 'heading', text: "What's Changed" },
      { kind: 'item', text: 'Let a flow whose vhost promotes nowhere be connected from Promote', link: { label: '#506', url: 'https://github.com/gsoultan/hermod/pull/506' } },
      { kind: 'item', text: 'Fix the flow page header', link: { label: '#508', url: 'https://github.com/gsoultan/hermod/pull/508' } },
      { kind: 'text', text: 'Full Changelog', link: { label: 'v1.30.0...v1.30.1', url: 'https://github.com/gsoultan/hermod/compare/v1.30.0...v1.30.1' } },
    ])
  })

  it('keeps plain lines as text and drops blank ones', () => {
    expect(parseReleaseNotes('First line\n\n# Big\nSecond line')).toEqual([
      { kind: 'text', text: 'First line' },
      { kind: 'heading', text: 'Big' },
      { kind: 'text', text: 'Second line' },
    ])
  })
})
