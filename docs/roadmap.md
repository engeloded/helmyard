# What is missing

Many features of the original framework are not here yet. This is the pipeline, roughly by size:

- **Orchestration.** Flows described in a file, with steps, gates, reviews and workers in their own worktrees, and pages to
  follow a run. This is the largest missing part.
- **Model routing.** Roles that choose the right agent and model, a fallback when one is unavailable, and tokens and cost
  for each piece of work.
- **Agents without a terminal**, for work that nobody needs to watch.
- **Windows.** tmux does not run there. WSL2 with the Linux version is the likely way, but nobody has tried it yet. I would
  welcome help.

I give no dates. The [issues](https://github.com/engeloded/sessionbay/issues) are the place to ask for something or to follow
it.
