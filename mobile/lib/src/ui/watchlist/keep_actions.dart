// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'dart:async';

import 'package:flutter/material.dart';

import '../../api/api_error.dart';
import '../../api/models.dart';
import '../../api/pointers.dart';
import '../../state/app_controller.dart';
import '../../state/keep.dart';
import '../../state/watchlist.dart';
import '../../values/value_codec.dart';
import '../cheats/table_actions.dart';
import '../texts.dart';
import '../theme.dart';
import '../widgets/dialogs.dart';

// "Garder après un redémarrage". Step 1: the Deck looks for the paths to the
// chosen values. The user restarts the game. Step 2: the values are found
// again, the paths checked, the entries converted. Nothing about it is stored
// in the app: it can be closed at any point.

/// The place of [e] is known now but will not hold after a game restart.
bool canKeep(AppController c, WatchEntry e) {
  final w = c.watchlist;
  final vt = ValueType.fromWire(e.type);
  return c.keepSupported &&
      vt != null &&
      !vt.isAll &&
      !e.hasModule &&
      !e.hasPointer &&
      w.addressOf(e) != null &&
      !c.keep.items.any((s) => c.keep.plan(s, w).covers(e.id));
}

/// [e] and the values found with it from the same table.
List<WatchEntry> keepGroup(AppController c, WatchEntry e) => [
      if (e.source == null)
        e
      else
        for (final o in c.watchlist.items)
          if (o.source?.table == e.source!.table && canKeep(c, o)) o
    ];

/// Values to find again for the second step, with their search.
List<({KeepSearch search, WatchEntry entry})> keepWanted(AppController c) => [
      if (c.keepSupported)
        for (final s in c.keep.items)
          for (final e in c.keep.plan(s, c.watchlist).missing) (search: s, entry: e)
    ];

/// The search whose second step finds [e] again, if any.
KeepSearch? keepSearchOf(AppController c, WatchEntry e) {
  if (!c.keepSupported) return null;
  for (final s in c.keep.items) {
    final p = c.keep.plan(s, c.watchlist);
    if ((p.stage == KeepStage.find || p.stage == KeepStage.checking) && p.covers(e.id)) return s;
  }
  return null;
}

String _names(Iterable<String> names) {
  final l = names.toList();
  return l.length > 6 ? '${l.take(6).join(', ')}…' : l.join(', ');
}

/// Plain-words explanation of a refusal, with the next step.
String keepErrorText(BuildContext context, Object error) {
  final t = l10n(context);
  if (error is! ApiException) return t.keepErrFailed;
  switch (error.code) {
    case 'same_process':
      return t.keepSameProcess;
    case 'no_path_left':
      return t.keepErrNoPath;
    case 'process_changed':
      return t.keepErrChanged;
    case 'scan_running':
      return t.tableErrScan;
    case 'no_process':
      return t.tableErrNotAttached;
    case 'process_lost':
      return t.tableErrProcessLost;
    case 'permission_denied':
      return t.tableErrPermission;
    case 'timeout':
      return t.keepErrTimeout;
    case 'not_found' || 'http_404':
      return t.keepErrGone;
  }
  final text = apiErrorText(context, error);
  return text == t.errGeneric(error.code) ? t.keepErrFailed : text;
}

Future<void> _tell(BuildContext context, String key, String title, List<String> body) =>
    tell(context, key: Key(key), title: title, body: body.join('\n\n'));

Future<void> _tellError(BuildContext context, Object e) {
  final t = l10n(context);
  final same = e is ApiException && e.code == 'same_process';
  return _tell(context, 'keep-error', same ? t.keepSameTitle : t.keepErrTitle,
      [keepErrorText(context, e)]);
}

/// Step 1: explains, lets the user choose among [entries], starts the search.
Future<void> startKeep(BuildContext context, AppController c, List<WatchEntry> entries) async {
  final sid = c.sessionId;
  final chosen = await showModalBottomSheet<List<WatchEntry>>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    builder: (_) => _KeepSheet(entries: entries, max: c.caps?.limits.pointerTargets ?? 32),
  );
  if (chosen == null || chosen.isEmpty || !context.mounted) return;
  try {
    c.checkSession(sid);
    final w = c.watchlist;
    final targets = {
      for (final e in chosen)
        if (w.byId(e.id) case final now? when w.addressOf(now) != null) now: w.addressOf(now)!
    };
    if (targets.isEmpty) return;
    await c.keep.start(targets);
  } on ApiException catch (e) {
    if (context.mounted) await _tellError(context, e);
  }
}

class _KeepSheet extends StatefulWidget {
  const _KeepSheet({required this.entries, required this.max});
  final List<WatchEntry> entries;
  final int max;
  @override
  State<_KeepSheet> createState() => _KeepSheetState();
}

class _KeepSheetState extends State<_KeepSheet> {
  late final Set<String> _ids = {for (final e in widget.entries.take(widget.max)) e.id};

  @override
  Widget build(BuildContext context) {
    final t = l10n(context);
    final full = _ids.length >= widget.max;
    final chosen = [for (final e in widget.entries) if (_ids.contains(e.id)) e];
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(16, 16, 16, 12),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(t.keepAction, style: Theme.of(context).textTheme.headlineSmall),
            const SizedBox(height: 8),
            Flexible(
              child: ListView(shrinkWrap: true, children: [
                Text(t.keepExplain, key: const Key('keep-explain')),
                const SizedBox(height: 8),
                if (widget.entries.length > widget.max)
                  Text(t.keepMax(widget.max), style: const TextStyle(color: Tokens.text2)),
                for (final e in widget.entries)
                  CheckboxListTile(
                    key: Key('keep-pick-${e.id}'),
                    contentPadding: EdgeInsets.zero,
                    value: _ids.contains(e.id),
                    onChanged: full && !_ids.contains(e.id)
                        ? null
                        : (v) => setState(() => v == true ? _ids.add(e.id) : _ids.remove(e.id)),
                    title: Text(e.label, maxLines: 1, overflow: TextOverflow.ellipsis),
                  ),
              ]),
            ),
            const SizedBox(height: 12),
            FilledButton.icon(
              key: const Key('keep-start'),
              onPressed: _ids.isEmpty ? null : () => Navigator.pop(context, chosen),
              icon: const Icon(Icons.push_pin),
              label: Text(t.keepStart(_ids.length)),
            ),
          ],
        ),
      ),
    );
  }
}

/// End of step 1.
Future<void> showKeepOutcome(BuildContext context, AppController c, KeepOutcome o) async {
  final t = l10n(context);
  final s = o.search;
  if (s == null) return _tellError(context, o.error!);
  String name(KeepTarget x) => c.watchlist.byId(x.id)?.label ?? x.label;
  final lost = [for (final x in s.targets) if (x.count == 0) x];
  c.keep.dismiss([for (final x in lost) x.id]);
  if (lost.length == s.targets.length) {
    return _tell(context, 'keep-none', t.keepNoneTitle, [t.keepNoneBody(_names(lost.map(name)))]);
  }
  await _tell(context, 'keep-step1', t.keepStep1Title, [
    t.keepRestartBody,
    if (lost.isNotEmpty) t.keepNoneFor(_names(lost.map(name))),
  ]);
}

/// Step 2 in one tap: attaches the restarted game if needed, asks for a
/// visible number, checks the paths and converts the entries. Can be left
/// and taken up again anywhere.
Future<void> continueKeep(BuildContext context, AppController c, String searchId) async {
  final k = c.keep;
  if (k.busy) return;
  k.busy = true;
  try {
    await _continue(context, c, searchId);
  } on ApiException catch (e) {
    if (e.code == 'same_process') unawaited(k.refresh().catchError((_) {}));
    if (context.mounted) await _tellError(context, e);
  } finally {
    k.busy = false;
  }
}

/// Attaches the restarted game; false when there is none.
Future<bool> _attachGame(BuildContext context, AppController c, String searchId) async {
  final t = l10n(context);
  await c.refreshGame();
  await c.listsLoaded;
  // Another game, or none: nothing is attached.
  final known = c.keep.byId(searchId) != null && c.game != null;
  final process = known ? bestCandidate(c.processes) : null;
  if (process == null) {
    if (context.mounted) {
      await _tell(context, 'keep-no-game', t.keepNoGameTitle, [t.keepNoGameBody]);
    }
    return false;
  }
  await c.attach(process.pid);
  return true;
}

/// Where the search [id] stands now.
KeepPlan _planOf(AppController c, String id) {
  final s = c.keep.byId(id);
  if (s == null) throw ApiException(status: 404, code: 'not_found');
  return c.keep.plan(s, c.watchlist);
}

Future<void> _continue(BuildContext context, AppController c, String searchId) async {
  final k = c.keep, w = c.watchlist;
  if (c.sessionId == null && !await _attachGame(context, c, searchId)) return;
  final sid = c.sessionId;
  await c.listsLoaded;
  await c.refreshModules();
  await k.refresh();
  if (!context.mounted) return;
  c.checkSession(sid);
  if (!w.ready) throw ApiException(status: 0, code: 'network');

  final plan = _planOf(c, searchId);
  switch (plan.stage) {
    case KeepStage.convert:
      return _convert(context, c, plan.proven, wanted: plan.proven.keys.toSet());
    case KeepStage.restart || KeepStage.checking:
      throw ApiException(status: 409, code: 'same_process');
    case KeepStage.save:
      return w.retry();
    case KeepStage.done || KeepStage.gone:
      return;
    case KeepStage.find || KeepStage.verify:
      return _findAndVerify(context, c, searchId, plan, sid);
  }
}

/// Finds the values again, then has the Deck check the paths against them.
Future<void> _findAndVerify(BuildContext context, AppController c, String searchId, KeepPlan plan,
    String? sid) async {
  final w = c.watchlist;
  final wanted = {for (final v in plan.open) v.target.id};
  final search = await _relocateMissing(context, c, searchId, plan, sid);
  if (search == null || !context.mounted) return;
  final (:now, :left) = search;

  final missing = {for (final e in now.missing) e.id};
  // Found inside the game's own data: permanent already.
  final direct = {for (final id in wanted) if (w.byId(id)?.hasModule ?? false) id};
  final found = {
    for (final v in now.open)
      if (!missing.contains(v.target.id)) v.target.id: ?w.addressOf(v.entry!)
  };
  if (missing.isNotEmpty) {
    if (found.isEmpty && direct.isEmpty) {
      if (!left) await _askScan(context, c, now.missing);
      return;
    }
    if (!await _confirmPartial(context, now.missing) || !context.mounted) return;
  }
  Map<String, KeepPath> paths = const {};
  if (found.isNotEmpty) {
    // The addresses only mean something in this process.
    await c.refreshSession();
    c.checkSession(sid);
    final s = await c.keep.verify(searchId, found);
    paths = {
      for (final id in found.keys)
        if (s.target(id) case final x? when x.count > 0) id: ?x.best.firstOrNull
    };
    if (!context.mounted) return;
  }
  await _convert(context, c, paths, wanted: {...found.keys, ...direct}, direct: direct);
}

/// Offers the search by value for what [plan] misses: one number is enough for
/// all the values of a block. Returns the plan afterwards and whether the user
/// gave up; null when the screen is gone.
Future<({KeepPlan now, bool left})?> _relocateMissing(BuildContext context, AppController c,
    String searchId, KeepPlan plan, String? sid) async {
  final tried = <String>{};
  var now = plan;
  while (true) {
    final next = now.missing.where((e) => e.source != null && tried.add(e.id)).firstOrNull;
    if (next == null) return (now: now, left: false);
    final r = await relocate(context, c, entry: next);
    if (!context.mounted) return null;
    c.checkSession(sid);
    now = _planOf(c, searchId);
    if (r == Relocation.left) return (now: now, left: true);
  }
}

/// Saves the permanent addresses and tells the result. [wanted]: values of
/// this round; [direct]: those that needed no path.
Future<void> _convert(BuildContext context, AppController c, Map<String, KeepPath> paths,
    {required Set<String> wanted, Set<String> direct = const {}}) async {
  final t = l10n(context);
  final w = c.watchlist;
  final failed = [
    for (final id in wanted)
      if (!paths.containsKey(id) && !direct.contains(id)) ?w.byId(id)
  ];
  final names = _names([for (final e in failed) e.label]);
  final saved = paths.isEmpty ? w.saved : await w.makePermanent(paths);
  c.keep.dismiss([for (final e in failed) e.id]);
  if (!context.mounted) return;
  final n = paths.length + direct.length;
  if (n == 0) return _tell(context, 'keep-none', t.keepNoneTitle, [t.keepNoneBody(names)]);
  await _tell(context, 'keep-done', t.keepDoneTitle, [
    t.keepDoneBody(n),
    if (failed.isNotEmpty) t.keepNoneFor(names),
    if (!saved) t.keepNotSaved,
  ]);
}

Future<bool> _confirmPartial(BuildContext context, List<WatchEntry> missing) {
  final t = l10n(context);
  return confirm(
    context,
    key: const Key('keep-partial'),
    title: t.keepPartialTitle,
    body: t.keepPartialBody(_names([for (final e in missing) e.label])),
    cancel: t.keepPartialLater,
    okKey: const Key('keep-partial-ok'),
    ok: t.keepPartialOk,
  );
}

/// Values no table can find: the usual scan, then a tap on the result.
Future<void> _askScan(BuildContext context, AppController c, List<WatchEntry> missing) async {
  final t = l10n(context);
  final go = await confirm(
    context,
    key: const Key('keep-scan'),
    title: t.keepScanTitle,
    body: [
      t.keepScanBody,
      for (final e in missing) '• ${e.label} (${typeLabel(context, e.type)})',
    ].join('\n'),
    okKey: const Key('keep-scan-go'),
    ok: t.keepScanGo,
  );
  if (go) c.tabIndex = 1;
}

/// A scan result is the value of [e]: remembers it, and finishes when it was
/// the last one.
Future<void> keepFoundByHand(
    BuildContext context, AppController c, KeepSearch s, WatchEntry e, String addr) async {
  c.watchlist.relocateEntry(e.id, addr);
  final left = c.keep.plan(s, c.watchlist).missing.length;
  if (left > 0) {
    showInfo(context, l10n(context).keepFoundOne(left));
    return;
  }
  c.tabIndex = 3;
  await continueKeep(context, c, s.id);
}

Future<void> _abandon(BuildContext context, AppController c, KeepSearch s) async {
  final t = l10n(context);
  final ok = await confirm(
    context,
    body: t.keepAbandonBody,
    okKey: const Key('keep-abandon-ok'),
    ok: t.keepAbandon,
  );
  if (!ok) return;
  try {
    await c.keep.delete(s.id);
  } on ApiException catch (e) {
    if (context.mounted) await _tellError(context, e);
  }
}

/// Cards of the watchlist: running search, pending ones, and the suggestion
/// for values found from a table.
List<Widget> keepCards(BuildContext context, AppController c) {
  if (!c.keepSupported) return const [];
  final t = l10n(context);
  final k = c.keep, w = c.watchlist;
  return [
    if (k.running case final run?)
      _KeepCard(
        key: const Key('keep-running'),
        icon: Icons.search,
        title: t.keepRunning,
        body: t.keepRunningBody,
        progress: (run.fraction,),
        action: OutlinedButton.icon(
          key: const Key('keep-cancel'),
          onPressed: run.scanId.isEmpty
              ? null
              : () => unawaited(k.cancel().catchError((Object e) {
                    if (context.mounted) unawaited(_tellError(context, e));
                  })),
          icon: const Icon(Icons.stop),
          label: Text(t.cancel),
        ),
      ),
    for (final s in k.items)
      ?_searchCard(context, c, k.plan(s, w)),
    if (k.running == null && k.fresh) ?_offer(context, c),
  ];
}

Widget? _searchCard(BuildContext context, AppController c, KeepPlan p) {
  final t = l10n(context);
  final id = p.search.id;
  final names = _names(p.names);
  final handOnly = p.missing.isNotEmpty && p.missing.every((e) => e.source == null);
  final (IconData icon, String title, String body, String label) = switch (p.stage) {
    KeepStage.restart || KeepStage.checking => (
        Icons.restart_alt,
        t.keepWaitTitle,
        '$names\n${t.keepRestartBody}',
        t.keepWaitDone
      ),
    KeepStage.find => (
        Icons.travel_explore,
        t.keepFindTitle,
        '$names\n${handOnly ? t.keepFindByHand : t.keepFindBody}',
        t.keepFindGo
      ),
    KeepStage.verify || KeepStage.convert => (
        Icons.push_pin,
        t.keepFindTitle,
        t.keepVerifyBody,
        t.keepFinish
      ),
    KeepStage.save when c.watchlist.sync == WatchSync.error => (
        Icons.cloud_off_outlined,
        t.keepDoneTitle,
        t.keepNotSaved,
        t.retry
      ),
    _ => (Icons.check, '', '', ''),
  };
  if (title.isEmpty) return null;
  final ready = p.stage != KeepStage.restart && p.stage != KeepStage.checking;
  final onPressed = c.keep.busy ? null : () => unawaited(continueKeep(context, c, id));
  return _KeepCard(
    key: Key('keep-card-$id'),
    icon: icon,
    title: title,
    body: body,
    onClose: c.keep.busy || p.stage == KeepStage.save
        ? null
        : () => unawaited(_abandon(context, c, p.search)),
    closeLabel: t.keepAbandon,
    progress: c.keep.busy ? (null,) : null,
    action: ready
        ? FilledButton(key: Key('keep-go-$id'), onPressed: onPressed, child: Text(label))
        : OutlinedButton(key: Key('keep-go-$id'), onPressed: onPressed, child: Text(label)),
  );
}

/// Suggests the action for the first table with values that would be lost.
Widget? _offer(BuildContext context, AppController c) {
  final t = l10n(context);
  final dismissed = c.keep.dismissed;
  for (final e in c.watchlist.items) {
    if (e.source == null || dismissed.contains(e.id) || !canKeep(c, e)) continue;
    final group = [for (final o in keepGroup(c, e)) if (!dismissed.contains(o.id)) o];
    return _KeepCard(
      key: const Key('keep-offer'),
      icon: Icons.push_pin_outlined,
      title: null,
      body: t.keepOffer(group.length),
      onClose: () => c.keep.dismiss([for (final o in group) o.id]),
      closeLabel: t.close,
      action: OutlinedButton(
        key: const Key('keep-offer-go'),
        onPressed: () => unawaited(startKeep(context, c, group)),
        child: Text(t.keepAction),
      ),
    );
  }
  return null;
}

class _KeepCard extends StatelessWidget {
  const _KeepCard({
    super.key,
    required this.icon,
    required this.title,
    required this.body,
    required this.action,
    this.onClose,
    this.closeLabel,
    this.progress,
  });
  final IconData icon;
  final String? title;
  final String body;
  final Widget action;
  final VoidCallback? onClose;
  final String? closeLabel;

  /// Set: shows a bar, indeterminate with a null value.
  final (double?,)? progress;

  @override
  Widget build(BuildContext context) => Card(
        margin: const EdgeInsets.fromLTRB(12, 8, 12, 0),
        child: Padding(
          padding: const EdgeInsets.fromLTRB(16, 8, 8, 12),
          child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
            Row(children: [
              Icon(icon, color: Tokens.accent),
              const SizedBox(width: 10),
              Expanded(
                child: Padding(
                  padding: const EdgeInsets.symmetric(vertical: 8),
                  child: title == null
                      ? Text(body)
                      : Text(title!, style: Theme.of(context).textTheme.titleMedium),
                ),
              ),
              if (onClose != null)
                IconButton(
                    key: const Key('keep-close'),
                    tooltip: closeLabel,
                    onPressed: onClose,
                    icon: const Icon(Icons.close)),
            ]),
            if (title != null) Padding(padding: const EdgeInsets.only(right: 8), child: Text(body)),
            const SizedBox(height: 10),
            if (progress case (final value,)) ...[
              Padding(
                padding: const EdgeInsets.only(right: 8),
                child: LinearProgressIndicator(value: value),
              ),
              const SizedBox(height: 10),
            ],
            Padding(padding: const EdgeInsets.only(right: 8), child: action),
          ]),
        ),
      );
}
