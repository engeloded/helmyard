import js from '@eslint/js'
import hooks from 'eslint-plugin-react-hooks'
import tseslint from 'typescript-eslint'

// Files that were over the limit of lines when it came, each with the phase of the refactor that
// removes it. The number is the most it may have, with room for branches that were open then.
// THIS LIST MAY ONLY SHRINK: never add to it and never raise a number, split the file instead.
const longFiles = {
  'src/api/types.ts': 1230, // B9
  'src/api/client.ts': 870, // B9
  'src/components/chat/chatOutbox.ts': 820, // B13
  'src/components/chat/ChatView.tsx': 790, // A5
  'src/routes/pages/SessionDetailPage.tsx': 720, // B11
  'src/components/advanced/useTerminalConnection.ts': 720, // B12
  'src/components/advanced/WebTerminal.tsx': 550, // B12; feat/helmyard-terminal takes it over 500
  'src/components/chat/chatDialog.ts': 560, // the parsing plan
  'scripts/offtoken-color-lint.mjs': 650, // no phase yet
  'scripts/contrast-floor-lint.mjs': 630, // no phase yet
}

const maxLines = (max) => ({ 'max-lines': ['error', { max }] })

// Which folders of src a folder must not import: lib may import only lib and api, hooks also not
// components, and components never pages. routes/shellContext is let through until B10 moves it to shell/.
const layers = { lib: 'routes|components|hooks', api: 'routes|components|hooks', hooks: 'routes|components', components: 'routes' }

// The files that imported upwards when the rule came. B10 removes them; this list may only shrink.
const upwardImports = [
  'src/lib/sessionLine.ts',
  'src/lib/sessionOrder.ts',
  'src/hooks/useLoginState.ts',
  'src/hooks/useLogout.ts',
  'src/hooks/usePaletteItems.ts',
  'src/hooks/useSessionSource.ts',
  'src/components/simple/MoreMenu.tsx',
  'src/components/simple/Rail.tsx',
  'src/components/simple/Sidebar.tsx',
  'src/components/simple/pages.ts',
  // Room for branches that were open when the rule came: feat/tabs-and-splits, feat/session-states, feat/helmyard-terminal.
  'src/hooks/useWorkspace.ts',
  'src/lib/workspace/address.ts',
  'src/lib/workspace/ask.ts',
  'src/lib/workspace/names.ts',
  'src/lib/sessionState.ts',
  'src/api/client.ts',
]

export default tseslint.config(
  { ignores: ['dist', 'coverage', 'playwright-report', 'test-results'] },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    linterOptions: { reportUnusedDisableDirectives: 'error' },
    plugins: { 'react-hooks': hooks },
    rules: {
      // TypeScript knows which names exist, also in the scripts' globals.
      'no-undef': 'off',
      'no-empty': ['error', { allowEmptyCatch: true }],
      '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_', caughtErrors: 'none' }],
      '@typescript-eslint/no-empty-object-type': ['error', { allowInterfaces: 'with-single-extends' }],
      // The other rules of this plugin are for the React Compiler, which this app does not use.
      'react-hooks/rules-of-hooks': 'error',
      'react-hooks/exhaustive-deps': 'warn',
      ...maxLines(500),
    },
  },
  { files: ['e2e/**', 'e2e-vm/**', 'src/__tests__/**'], rules: maxLines(1000) },
  ...Object.entries(longFiles).map(([file, max]) => ({ files: [file], rules: maxLines(max) })),
  ...Object.entries(layers).map(([folder, above]) => ({
    files: [`src/${folder}/**`],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          patterns: [
            {
              regex: `^(@/|(\\.\\./)+)(?!routes/shellContext$)(${above})/`,
              message: `${folder}/ is below that folder: see "Limits" in CONTRIBUTING.md.`,
            },
          ],
        },
      ],
    },
  })),
  { files: upwardImports, rules: { 'no-restricted-imports': 'off' } },
  {
    // Fakes of xterm.js, and its insides, which have no types.
    files: ['e2e/**', 'src/__tests__/**'],
    rules: {
      '@typescript-eslint/no-explicit-any': 'off',
      '@typescript-eslint/no-this-alias': 'off',
      // What a terminal shows is full of control characters and of spaces that count.
      'no-control-regex': 'off',
      'no-regex-spaces': 'off',
      // Playwright wants the empty pattern of "({}, testInfo)".
      'no-empty-pattern': 'off',
    },
  },
)
