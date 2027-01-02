"""Rewriting tickets of any older form into the canonical one, and repairing the index."""

from __future__ import annotations

import dataclasses
from collections.abc import Sequence
from pathlib import Path

from sessionbay_tasks import chunk_sidecar, index_file
from sessionbay_tasks.corpus import CorpusReader, Scanned
from sessionbay_tasks.errors import IndexMissingError
from sessionbay_tasks.history import (
    HistoryContractError,
    history_path,
    read_verified_history,
    render_history_reference,
)
from sessionbay_tasks.model import Ticket, TicketType
from sessionbay_tasks.release_evidence import extract_release_evidence_section
from sessionbay_tasks.ticket_file import (
    file_name,
    parse_file,
    parse_legacy_file,
    render,
    render_migrated,
    split_dependencies,
)


@dataclasses.dataclass
class Plan:
    """What a write does: the new files with their content, and the files that go."""

    writes: dict[Path, str]
    deletes: set[Path] = dataclasses.field(default_factory=set)


class CorpusMigration(CorpusReader):
    """The migration of a board of files. Part of the files backend."""

    def migrate_corpus(
        self, *, ticket_ids: Sequence[str] | None = None, dry_run: bool = True, commit: bool = True
    ) -> dict:
        """Rewrite all tickets, or only those of *ticket_ids* with their rows in the index.

        The answer says what changes, for a dry run and for a real one. Either all of it is
        written or nothing.
        """
        if dry_run:
            return self._migration_plan(ticket_ids)[0]
        with self._write_lock():
            self._pre_write_checks()
            manifest, plan = self._migration_plan(ticket_ids)
            what = "canonicalize task corpus" if ticket_ids is None else "migrate selected tickets"
            self._write_plan(plan, self._message(what) if commit else None)
            return {**manifest, "apply": True}

    def reconcile_index(self, *, dry_run: bool = True, commit: bool = True) -> dict:
        """Add a row for every ticket that has none. All other rows stay as they are, unlike
        with the migration, which writes the index anew."""
        with self._write_lock():
            if not dry_run:
                self._pre_write_checks()
            if not self._index_path.exists():
                raise IndexMissingError(str(self._index_path))
            text = self._index_path.read_text(encoding="utf-8")
            listed = set(self.project.ids.index_row.findall(text))
            missing = sorted(
                (t for t in self._scan_all(include_archived=True) if t.id not in listed),
                key=lambda t: (t.number, t.id),
            )
            result = {"apply": not dry_run, "rows_added": [ticket.id for ticket in missing]}
            if dry_run or not missing:
                return result
            for ticket in missing:
                text = index_file.insert_row(
                    self.project.ids, text, index_file.build_row(ticket), ticket.status
                )
            self._write_plan(
                Plan({self._index_path: text}),
                self._message("restore missing INDEX.md rows") if commit else None,
                undo_failed_commit=True,
            )
            return result

    def _migration_plan(self, ticket_ids: Sequence[str] | None) -> tuple[dict, Plan]:
        scanned = self._scan_migration_entries()
        selected = self._selected_ids(ticket_ids, scanned)
        merged = _documents_to_merge(scanned, selected)
        self._refuse_lost_members(scanned, merged)
        gone = {source for sources in merged.values() for source in sources}
        entries = [entry for entry, _canonical in scanned if entry.path not in gone]
        chosen = [entry for entry in entries if selected is None or entry.ticket.id in selected]
        chosen_paths = {entry.path for entry in chosen}
        new_ids = {
            path: new_id
            for path, new_id in self._migration_renumbering(entries).items()
            if path in chosen_paths
        }
        all_ids = {new_ids.get(entry.path, entry.ticket.id) for entry in entries}

        plan = Plan({}, set(gone))
        targets: set[Path] = set()
        tickets: list[Ticket] = []
        old_ids: dict[str, str] = {}
        changed: list[str] = []
        dropped_by_id: dict[str, list[str]] = {}
        compacted: dict[str, str] = {}
        for entry in sorted(chosen, key=lambda entry: entry.ticket.id):
            source_id = entry.meta.get("Ticket", entry.ticket.id).strip() or entry.ticket.id
            ticket = dataclasses.replace(
                entry.ticket, id=new_ids.get(entry.path, entry.ticket.id)
            )
            canonical, dropped = self._canonical_ticket(ticket, all_ids)
            target = self._status_dir(canonical.status.to_dir()) / file_name(canonical)
            targets.add(target)
            body = render_migrated(self.project.ids, canonical, source_ticket_id=source_id)
            body += _merged_documents(merged.get(entry.path, []))
            body, detail = self._shortened(canonical, body)
            if detail is not None:
                path = history_path(self.project.ids, self._tasks_dir, canonical.id)
                plan.writes[path] = detail
                compacted[canonical.id] = str(path.relative_to(self._tasks_dir))
            plan.writes[target] = body
            tickets.append(dataclasses.replace(canonical, body=body))
            old_ids[canonical.id] = entry.ticket.id
            if entry.path != target:
                plan.deletes.add(entry.path)
            if entry.path != target or entry.path.read_text(encoding="utf-8") != body:
                changed.append(ticket.id)
            if dropped:
                dropped_by_id[ticket.id] = dropped
        for path, new_id in new_ids.items():
            self._move_members(entries, path, new_id, plan)
        if len(targets) != len(chosen):
            raise ValueError("cannot migrate corpus with duplicate canonical ticket paths")

        renumbered = {entry.ticket.id for entry in entries if entry.path in new_ids}
        index = self._migrated_index(tickets, selected, changed, old_ids, renumbered)
        index_changed = (
            not self._index_path.exists() or self._index_path.read_text(encoding="utf-8") != index
        )
        if index_changed:
            plan.writes[self._index_path] = index

        def name(path: Path) -> str:
            return str(path.relative_to(self._tasks_dir))

        manifest = {
            "apply": False,
            "ticket_count": len(chosen),
            "tickets_changed": sorted(changed),
            "index_changed": index_changed,
            "dropped_dependencies": dict(sorted(dropped_by_id.items())),
            "compacted_tickets": dict(sorted(compacted.items())),
            "renumbered_tickets": {
                name(path): new_ids[path] for path in sorted(new_ids, key=str)
            },
            "consolidated_legacy_files": {
                name(target): [name(source) for source in merged[target]]
                for target in sorted(merged, key=str)
            },
        }
        if selected is not None:
            manifest["selected_ticket_ids"] = sorted(selected)
        return manifest, plan

    def _refuse_lost_members(
        self, scanned: Sequence[tuple[Scanned, bool]], merged: dict[Path, list[Path]]
    ) -> None:
        """An Epic with members must not go into a ticket that is none."""
        tickets = {entry.path: entry.ticket for entry, _canonical in scanned}
        for target, sources in merged.items():
            kept = tickets[target]
            sidecar = chunk_sidecar.path_for(self._tasks_dir, kept.id)
            epics = [s.name for s in sources if tickets[s].type is TicketType.EPIC]
            if kept.type is not TicketType.EPIC and epics and sidecar.exists():
                raise ValueError(
                    f"{epics[0]} is an Epic with members in {sidecar.relative_to(self._tasks_dir)}, and "
                    f"{target.name} has the same id: give one of them another id"
                )

    def _move_members(
        self, entries: Sequence[Scanned], path: Path, new_id: str, plan: Plan
    ) -> None:
        """Let the list of members follow its Epic to the new id. With two Epics of the old id
        nobody can tell whose it is."""
        old = next(entry.ticket for entry in entries if entry.path == path)
        sidecar = chunk_sidecar.path_for(self._tasks_dir, old.id)
        members = chunk_sidecar.read(self._tasks_dir, old.id)
        if members is None or old.type is not TicketType.EPIC:
            return
        target = chunk_sidecar.path_for(self._tasks_dir, new_id)
        if target.exists():
            raise ValueError(
                f"{old.id} would become {new_id}, and {target.relative_to(self._tasks_dir)} is there "
                "already: remove it, or give the Epic another id"
            )
        epics = [e for e in entries if e.ticket.id == old.id and e.ticket.type is TicketType.EPIC]
        if len(epics) > 1:
            raise ValueError(
                f"cannot tell which of {len(epics)} Epics {old.id} has the members in "
                f"{sidecar.relative_to(self._tasks_dir)}: give all but one another id"
            )
        plan.writes[target] = chunk_sidecar.with_epic(sidecar.read_text(encoding="utf-8"), new_id)
        plan.deletes.add(sidecar)

    def _selected_ids(
        self, ticket_ids: Sequence[str] | None, scanned: Sequence[tuple[Scanned, bool]]
    ) -> frozenset[str] | None:
        if ticket_ids is None:
            return None
        selected = frozenset(ticket_ids)
        invalid = sorted(ticket_id for ticket_id in selected if self.project.ids.parse(ticket_id) is None)
        if invalid:
            raise ValueError("invalid ticket id " + ", ".join(invalid))
        unknown = sorted(selected - {entry.ticket.id for entry, _canonical in scanned})
        if unknown:
            raise ValueError("unknown ticket " + ", ".join(unknown))
        return selected

    def _migrated_index(
        self,
        tickets: list[Ticket],
        selected: frozenset[str] | None,
        changed: list[str],
        old_ids: dict[str, str],
        renumbered: set[str],
    ) -> str:
        if selected is None:
            return index_file.render(self.project.files.index_title, tickets)
        if not self._index_path.exists():
            raise IndexMissingError(str(self._index_path), operation="migrate")
        index = self._index_path.read_text(encoding="utf-8")
        to_write = [t for t in tickets if t.id in changed or old_ids[t.id] in renumbered]
        # Of two tickets with one id, the renumbered one comes first: writing its row removes
        # the old id's, which the other ticket then puts back.
        to_write.sort(key=lambda ticket: old_ids[ticket.id] == ticket.id)
        for ticket in to_write:
            index = index_file.replace_row(
                self.project.ids, index, old_ids[ticket.id], ticket, canonical_order=True
            )
        return index

    # ------------------------------------------------------------------ long tickets

    def _shortened(self, ticket: Ticket, body: str) -> tuple[str, str | None]:
        """The ticket's file within the size limit, and the new detail file when it was too
        long. A ticket that was shortened before is written anew from its detail file."""
        ids = self.project.ids
        limit = self.project.files.max_ticket_bytes
        if limit is not None and len(body.encode("utf-8")) > limit:
            detail = _merged_history(history_path(ids, self._tasks_dir, ticket.id), body)
            short = self._render_compacted_ticket_body(ticket, detail, body)
            new_detail: str | None = detail
        elif "## Historical detail" in body:
            try:
                known = read_verified_history(ids, self._tasks_dir, ticket.id, body)
            except HistoryContractError as exc:
                raise ValueError(f"cannot migrate compact ticket {ticket.id}: {exc}") from exc
            assert known is not None
            short, new_detail = self._render_compacted_ticket_body(ticket, known, body), None
        else:
            return body, None
        if limit is not None and len(short.encode("utf-8")) > limit:
            raise ValueError(f"canonical ticket {ticket.id} exceeds the {limit}-byte cap")
        return short, new_detail

    def _render_compacted_ticket_body(self, ticket: Ticket, history: str, document: str) -> str:
        """The template with a link to the detail file. The release evidence moves along from
        *document*, as the release report reads it only here."""
        reference = render_history_reference(self.project.ids, ticket.id, history)
        rendered = render(
            self.project.ids, dataclasses.replace(ticket, body=reference), body_is_document=False
        )
        evidence = extract_release_evidence_section(document)
        if evidence is None:
            return rendered
        content = evidence.strip()
        section = "## Release Evidence" + (f"\n\n{content}\n" if content else "\n")
        return f"{rendered.rstrip()}\n\n{section}"

    # ------------------------------------------------------------------ parts of the plan

    def _scan_migration_entries(self) -> list[tuple[Scanned, bool]]:
        """Every Markdown file in a status folder, and whether its name is canonical. One that
        is no ticket stops the migration, which could not say that the board is in order."""
        entries: list[tuple[Scanned, bool]] = []
        rejected: list[str] = []
        for path, dir_name in self._markdown_paths():
            canonical = parse_file(self.project, path, dir_name)
            parsed = canonical or parse_legacy_file(self.project, path, dir_name)
            if parsed is None:
                rejected.append(str(path.relative_to(self._tasks_dir)))
            else:
                entries.append((Scanned(parsed[0], path, dir_name, parsed[1]), canonical is not None))
        if rejected:
            raise ValueError(
                "cannot migrate noncanonical or unparseable task files: " + ", ".join(rejected)
            )
        return entries

    def _migration_renumbering(self, entries: Sequence[Scanned]) -> dict[Path, str]:
        """New ids for tickets that share one. An archived ticket keeps it, else the first by
        its path."""
        by_id: dict[str, list[Scanned]] = {}
        for entry in entries:
            by_id.setdefault(entry.ticket.id, []).append(entry)
        next_number = max((entry.ticket.number for entry in entries), default=0) + 1
        renumbered: dict[Path, str] = {}
        for ticket_id in sorted(by_id):
            same = sorted(by_id[ticket_id], key=lambda e: (e.dir_name != "archived", str(e.path)))
            for entry in same[1:]:
                renumbered[entry.path] = self.project.ids.format(next_number)
                next_number += 1
        return renumbered

    def _canonical_ticket(self, ticket: Ticket, all_ids: set[str]) -> tuple[Ticket, list[str]]:
        """The ticket with every field filled, and the dependencies that are no tickets, which
        become a remark."""
        dependencies, dropped = split_dependencies(self.project.ids, ticket.depends_on, all_ids)
        related = ticket.related.strip() or "None"
        if dropped:
            note = "legacy dependencies: " + "; ".join(dropped)
            related = note if related == "None" else f"{related}; {note}"
        today = self._today_str()
        return dataclasses.replace(
            ticket,
            title=ticket.title.strip() or ticket.id,
            component=self.project.components.normalize(ticket.component.strip() or "Uncategorized"),
            created=ticket.created.strip() or today,
            updated=ticket.updated.strip() or today,
            depends_on=tuple(dependencies),
            related=related,
        ), dropped


def _documents_to_merge(
    scanned: Sequence[tuple[Scanned, bool]], selected: frozenset[str] | None
) -> dict[Path, list[Path]]:
    """Files with other names that go into the one canonical file of their ticket."""
    by_id: dict[str, list[tuple[Scanned, bool]]] = {}
    for entry, canonical in scanned:
        by_id.setdefault(entry.ticket.id, []).append((entry, canonical))
    merged: dict[Path, list[Path]] = {}
    for ticket_id, entries in by_id.items():
        canonical_paths = [entry.path for entry, canonical in entries if canonical]
        others = sorted(entry.path for entry, canonical in entries if not canonical)
        if len(canonical_paths) == 1 and others and (selected is None or ticket_id in selected):
            merged[canonical_paths[0]] = others
    return merged


def _merged_documents(sources: Sequence[Path]) -> str:
    if not sources:
        return ""
    return "\n\n## Consolidated legacy documents\n" + "".join(
        f"\n### Source: `{source.name}`\n\n{source.read_text(encoding='utf-8').strip()}\n"
        for source in sources
    )


def _merged_history(path: Path, body: str) -> str:
    """The detail file with *body* added, so that shortening again loses nothing."""
    if not path.exists():
        return body
    existing = path.read_text(encoding="utf-8")
    return existing if body in existing else f"{existing.rstrip()}\n\n---\n\n{body}"
