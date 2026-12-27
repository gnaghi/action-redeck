// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:redeck_mobile/src/ui/widgets/logo.dart';

import 'support/harness.dart';

void main() {
  testWidgets('the first screen shows the logo and the scan button', (tester) async {
    final h = Harness(tester);
    await h.start();
    final image = find.descendant(of: find.byType(Logo), matching: find.byType(Image));
    await tester.runAsync(() => precacheImage(
        tester.widget<Image>(image).image, tester.element(image)));
    await h.settle();
    expect(tester.takeException(), isNull);
    expect(tester.getSize(image), const Size(320, 192));
    expect(find.bySemanticsLabel('Action ReDeck'), findsWidgets);
    expect(find.byKey(const Key('pair-scan')).hitTestable(), findsOneWidget);
    await h.stop();
  });
}
