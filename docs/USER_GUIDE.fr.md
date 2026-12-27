# Guide d'utilisation

[English](USER_GUIDE.md)

- [Installation](#installation)
- [Associer le téléphone](#associer-le-téléphone)
- [Trouver et modifier une valeur](#trouver-et-modifier-une-valeur)
- [Créer un cheat](#créer-un-cheat)
- [Utiliser une table de cheats](#utiliser-une-table-de-cheats)
- [Garder les valeurs après un redémarrage](#garder-les-valeurs-après-un-redémarrage)
- [Dépannage](#dépannage)
- [Options du démon](#options-du-démon)
- [Mettre à jour et désinstaller](#mettre-à-jour-et-désinstaller)

Sauvegardez votre partie avant de modifier quoi que ce soit. Une mauvaise valeur
peut faire planter un jeu ou se retrouver dans sa sauvegarde.

## Installation

### Sur le Deck, avec Decky

[Decky Loader](https://github.com/SteamDeckHomebrew/decky-loader) doit d'abord
être installé, une fois, en mode Bureau. Le reste se passe en mode Jeu.

1. Copiez `redeck-decky-<version>.zip` sur le Deck, par exemple dans
   `~/Downloads`.
2. Appuyez sur le bouton `…`, ouvrez l'onglet Decky, puis ses paramètres (roue
   dentée).
3. Dans **Général**, activez le **mode développeur**.
4. Dans **Développeur**, choisissez **Installer un plugin depuis un fichier ZIP**
   et prenez le fichier.
5. Ouvrez le plugin **Action ReDeck** et touchez **Installer Action ReDeck**.

Pour vérifier, touchez **Installation → Tester le moteur**. Il doit afficher
« Moteur OK ».

### Sur le Deck, sans Decky

Copiez `redeck`, `redeck.service` et `install-deck.sh` dans le même dossier du
Deck. Dans Konsole, depuis ce dossier :

```sh
sh install-deck.sh
~/redeck/redeck selftest
systemctl --user start redeck
~/redeck/redeck pair
```

La dernière commande affiche le QR code. `systemctl --user stop redeck` arrête le
démon.

### Sur le téléphone

Installez le fichier `.apk`. Android demande une fois l'autorisation d'installer
des applications depuis cette source.

## Associer le téléphone

Le téléphone et le Deck doivent être sur le même réseau.

1. Dans le plugin, activez **Action ReDeck**, puis touchez **Afficher le QR
   code**.
2. Dans l'application, touchez **Scanner le QR code**. Vous pouvez aussi coller
   l'URL d'appairage.

C'est à faire une seule fois. La connexion est chiffrée, et le téléphone vérifie
qu'il parle bien à votre Deck. Scannez de nouveau le code si l'adresse du Deck
change ; lui réserver une adresse dans votre box évite cela.

Pour retirer l'accès à tous les téléphones, touchez **Ré-appairer (nouveau
code)** dans le plugin.

## Trouver et modifier une valeur

Supposons que vous ayez 100 pièces d'or.

1. Lancez le jeu et chargez votre partie.
2. Onglet **Jeu** : touchez **Attacher à …**. Le bon processus est déjà choisi.
3. Onglet **Scan** : choisissez le type **Tous**, saisissez `100`, touchez **Lancer
   le scan**. Il y a en général des milliers de résultats.
4. Dans le jeu, dépensez ou gagnez de l'or.
5. **Scan suivant** : saisissez le nouveau montant. Recommencez jusqu'à ce qu'il
   ne reste que quelques résultats.
6. Onglet **Résultats** : sélectionnez-les, puis **Écrire la sélection**, ou
   **Suivre** pour les garder dans l'onglet **Suivi**.

Dans le suivi, une valeur peut être nommée, modifiée ou gelée. Une valeur gelée
est réécrite plusieurs fois par seconde.

### Quand le nombre n'est pas affiché

Pour une barre de vie, commencez par **Valeur inconnue**, puis utilisez
**Diminuée** après chaque coup reçu et **Augmentée** après chaque soin.
**Inchangée** aide aussi, quand il ne s'est rien passé. Choisissez d'abord un
type : `float32` est courant pour les barres, `int32` pour les compteurs.

### Bon à savoir

- **Tous** cherche toutes les sortes de nombres. La même adresse peut apparaître
  plusieurs fois, une par type.
- Beaucoup de jeux affichent un nombre arrondi : `100` peut être enregistré
  `99.7`. **Tous** et la précision **Arrondie** en tiennent compte.
- **Mettre le jeu en pause pendant le scan** aide pour les valeurs qui bougent
  tout le temps.
- **Annuler le dernier tour** revient en arrière après un scan lancé trop tôt.
- Il peut rester plusieurs résultats parce que le jeu a vraiment plusieurs
  compteurs : l'or en banque, l'or de la partie, le total gagné. Dans beaucoup de
  jeux Unity, leur nom s'affiche sous la valeur.
- Une valeur qui revient aussitôt n'est qu'une copie pour l'affichage.
  Cherchez-en une autre, ou créez un cheat à partir d'elle.

## Créer un cheat

Une valeur gelée a ses limites : elle ne peut plus monter, et elle est perdue
quand le jeu la déplace. Un cheat modifie la partie du jeu qui écrit la valeur.

1. Ouvrez le menu d'une valeur, dans les résultats ou le suivi, et choisissez
   **Créer un cheat**.
2. Jouez, et faites changer la valeur : dépensez de l'or, prenez un coup. Les
   parties du jeu qui la modifient apparaissent, avec ce qu'elles font.
3. Choisissez-en une, puis l'effet :

   | Effet | Résultat |
   |---|---|
   | **Ne baisse plus** | les pertes sont annulées |
   | **Ne monte plus** | les gains sont annulés |
   | **Ne change plus** | les deux sont annulés |
   | **Gains multipliés** | ce que vous gagnez est multiplié, les pertes restent normales |
   | **Valeur fixe** | chaque changement donne cette valeur |

4. Donnez-lui un nom. Il est rangé dans **Mes cheats**, dans l'onglet **Cheats**,
   désactivé. Activez-le quand vous voulez.

L'application vous prévient quand la même partie du jeu modifie aussi d'autres
valeurs. « Ne baisse plus » sur une barre de vie peut alors protéger aussi les
ennemis.

Désactiver un cheat remet le jeu comme avant. Un cheat survit au redémarrage du
jeu, mais peut cesser de fonctionner après une mise à jour de celui-ci.

Quand il reste de deux à huit résultats, l'application propose un cheat pour
chacun, l'un après l'autre.

## Utiliser une table de cheats

Les tables sont les fichiers `.CT` de Cheat Engine. Il en existe souvent
plusieurs pour un jeu : prenez celle qui vise votre version.

1. Copiez le fichier sur le téléphone.
2. Onglet **Cheats** : **Importer une table .CT**.
3. Activez ses cheats avec leur interrupteur, ou ajoutez ses valeurs au suivi.

Le code d'origine du jeu est toujours comparé à celui de la table avant toute
modification. **Prévu pour une autre version du jeu** signifie qu'il est
différent : ce cheat est inutilisable, et rien n'a été écrit.

Ce qui ne peut pas être utilisé est listé avec sa raison. Voir
[les tables de cheats](CHEAT_TABLES.md) (en anglais).

**Retrouver les valeurs** : certaines tables ont besoin d'un script pour savoir
où sont leurs valeurs. Saisissez un ou deux nombres visibles dans le jeu, et le
Deck trouve les autres.

## Garder les valeurs après un redémarrage

Les valeurs changent en général de place quand le jeu redémarre : le suivi les
marque alors **Partie précédente**. Pour les retrouver sans recherche :

1. Dans le suivi, choisissez **Garder après un redémarrage** dans le menu d'une
   valeur.
2. Quand l'application le demande, quittez complètement le jeu, relancez-le et
   chargez votre partie.
3. Retrouvez les valeurs une dernière fois, comme l'application l'indique.

Leur place est ensuite connue. Cela ne marche pas pour toutes les valeurs.

## Dépannage

`~/redeck/redeck doctor` vérifie le système et explique chaque problème. Il ne
modifie rien. Le plugin le lance depuis **Diagnostic**.

| Problème | Que faire |
|---|---|
| Aucun jeu détecté | Lancez-le depuis Steam. Pour un jeu lancé autrement, voir [Options du démon](#options-du-démon). |
| Deck injoignable | Vérifiez que les deux appareils sont sur le même réseau et que le démon tourne. Les réseaux « invités » isolent souvent les appareils. |
| Jeton refusé | Scannez de nouveau le QR code. |
| Le démon s'arrête aussitôt | Il a besoin du réseau : connectez le Wi-Fi, puis relancez-le. Le journal est dans `journalctl --user -u redeck`. |
| Permission refusée | Un jeu Linux natif lancé hors de Steam peut être illisible. |
| Écriture refusée, anti-cheat | C'est voulu. Voir ci-dessous. |
| Pas de place pour ajouter du code | Le jeu n'a aucun emplacement libre pour ce cheat. |
| Créer un cheat est indisponible | Le système n'autorise pas un programme à surveiller la mémoire. SteamOS l'autorise tel qu'il est livré. |
| Le jeu a planté | Des valeurs ont sans doute été écrites au mauvais endroit. Relancez-le : rien n'a été modifié sur le disque. |

**Jeux en ligne.** Un jeu uniquement en ligne contre d'autres joueurs (PUBG,
Counter-Strike, Apex…) est refusé : ni recherche, ni lecture, ni écriture. Aucune
option ne lève ce refus. Un jeu qui a aussi un mode solo, ou qui est coopératif,
reste utilisable ; en coopération, demandez l'accord des autres joueurs.

**Anti-cheat.** Si EasyAntiCheat ou BattlEye est présent, l'écriture est refusée.
Certains jeux solo en contiennent un malgré tout. L'option
`--allow-anticheat-writes` lève ce refus, à vos risques : ne l'utilisez jamais
pour un jeu qui se connecte en ligne.

**Après un plantage du démon**, des cheats peuvent rester dans le jeu. Ils sont
affichés comme activés, peuvent être désactivés, et disparaissent avec le jeu.

## Options du démon

`redeck serve --help` les affiche. Pour en utiliser une avec le service, lancez
`systemctl --user edit redeck` dans Konsole et écrivez :

```ini
[Service]
ExecStart=
ExecStart=%h/redeck/redeck serve --allow-any-process
```

puis `systemctl --user restart redeck`.

| Option | Effet |
|---|---|
| `--allow-any-process` | s'attacher à n'importe lequel de vos programmes, pour les jeux lancés hors de Steam |
| `--allow-anticheat-writes` | écrire malgré la présence d'un anti-cheat |
| `--listen ADRESSE[:PORT]` | écouter sur cette adresse au lieu de celle trouvée |
| `--lang fr` ou `en` | langue, celle du système par défaut |

## Mettre à jour et désinstaller

Pour mettre à jour, installez le nouveau zip dans Decky de la même façon, puis
touchez **Mettre à jour** dans le plugin. Installez le nouvel `.apk` par-dessus
l'ancien. Les téléphones restent associés.

Pour désinstaller, touchez **Installation → Désinstaller Action ReDeck** *avant*
de retirer le plugin de Decky. Vos données sont conservées, sauf si **Supprimer
aussi les données** est activé.

| Chemin | Contenu |
|---|---|
| `~/redeck/` | le programme |
| `~/.config/systemd/user/redeck.service` | le service |
| `~/.config/redeck/` | appairage et réglages |
| `~/.local/share/redeck/` | listes de suivi, tables, recherches |
