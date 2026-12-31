// Preloaded through NODE_OPTIONS into every Node process a real preview
// starts. It holds the Pulumi program before its first line, so the preview
// cannot finish while a test looks for its processes. Pulumi's short helper
// processes run as usual. The hold ends by itself, so a process that a failed
// test leaves behind does not stay.
const HOLD_MS = 120000;

if (/[\\/]@pulumi[\\/]pulumi[\\/]cmd[\\/]run[\\/]/.test(process.argv[1] ?? '')) {
  await new Promise((resolve) => setTimeout(resolve, HOLD_MS));
}
