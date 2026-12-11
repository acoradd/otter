# Otter 1.1 — Spécification

La 1.1 étend la v1 (`docs/specs/scope-v1.md`, livrée en 1.0.x) sans en changer les principes : appli desktop 100 % locale, une base SQLite, Go source de vérité, « ce que tu vois est ce qui est envoyé ». Tout ce que la v1 décrit reste valable ; ce document ne décrit que ce qui s'ajoute ou change.

Les décisions d'architecture sont dans les ADR 0007 (variables dynamiques et pré-script), 0008 (dossier synchronisé avec Git) et 0009 (protocoles). En cas d'ambiguïté non couverte ici, poser la question plutôt que d'inventer.

---

## 1. Périmètre

### Inclus

1. **Variables dynamiques** : `{{$uuid}}`, `{{$timestamp}}`… calculées à chaque envoi.
2. **Script pre-request** : un script par requête, exécuté avant l'envoi, qui pose des variables.
3. **Dossier synchronisé** : un workspace peut être lié à un dossier (en général dans un dépôt Git) où Otter écrit la collection en fichiers lisibles, et relit ce qui change à côté.
4. **Autres protocoles** : GraphQL, WebSocket, SSE, gRPC.

### Hors périmètre (1.1)

- Collection runner.
- Flows d'auth dédiés (OAuth2, Digest, NTLM) : l'auth passe toujours par des headers et des variables.
- Actions Git dans Otter (commit, pull, push, branches) : elles restent dans l'outil Git de l'utilisateur.
- Synchronisation cloud, collaboration.

---

## 2. Variables dynamiques

Noms réservés, préfixés par `$`, utilisables partout où `{{var}}` l'est (URL, headers, body, champs, paramètres) :

| Variable | Valeur |
|---|---|
| `{{$uuid}}` | UUID v4 |
| `{{$timestamp}}` | secondes Unix |
| `{{$timestampMs}}` | millisecondes Unix |
| `{{$isoTimestamp}}` | date ISO 8601 UTC (`2026-12-09T10:15:30.123Z`) |
| `{{$randomInt}}` | entier de 0 à 1000 |
| `{{$randomAlphanumeric}}` | 16 caractères `[A-Za-z0-9]` |

Alias (noms de Postman et Bruno, les collections importées marchent telles quelles) : `{{$guid}}` et `{{$randomUUID}}` → `$uuid`, `{{$randomAlphaNumeric}}` → `$randomAlphanumeric`. Les alias partagent la valeur de leur variable dans un envoi.

- **Calculées à l'envoi**, une fois par envoi : la même variable utilisée deux fois dans une requête a la même valeur. Chaque copie d'un envoi multiple a les siennes.
- **Aperçu** : la variable reste écrite `{{$uuid}}` ; l'onglet Variables la liste (badge « dynamique », « tirée à l'envoi, utilisée dans : … ») ; aucune alerte « variable non définie ». Le `Content-Length` d'un body qui en contient est « calculé à l'envoi ».
- **Priorité** : une variable définie par l'utilisateur avec le même nom (`$uuid`) l'emporte (cas d'un import qui en définit une).
- **Historique et « Requête envoyée »** : montrent les valeurs réellement envoyées.
- **Génération de code / Copier en cURL** : la valeur est tirée au moment de la génération quand « Remplacer les variables » est coché ; sinon `{{$uuid}}` reste tel quel.
- **Vérification des body JSON et XML** : Otter vérifie le body tel qu'il sera envoyé (la vérification JSON de Monaco, qui ignore les variables, est coupée). Une variable peut se trouver partout où Go la remplace ; sa valeur (ou, pour une valeur tirée à l'envoi, un exemple de même forme fourni par Go) est vérifiée là où elle tombe : texte laissé sans guillemets en JSON, guillemet qui casse une chaîne, `<` ou `&` en XML → avertissement. Une erreur de syntaxe → erreur. Une variable définie nulle part reste signalée en rouge comme avant.
- `resolve` reste pur : les valeurs sont tirées par le service d'envoi et passées à `resolve` comme une couche (ADR 0007).

---

## 3. Script pre-request

- Nouvel onglet de l'éditeur de requête : **Script** devient **Scripts**, avec un sélecteur « Avant l'envoi » / « Après la réponse » et un seul éditeur à la fois (pleine largeur, lisible sur petit écran). Nouvelle colonne `request.pre_script`.
- Exécuté dans `goja`, juste avant l'envoi, avec la même limite de 2 s.

```js
req.method, req.url, req.headers, req.body   // la requête telle que résolue, en lecture seule
bru.setVar(key, value)    // variable de cet envoi uniquement (couche « script »)
bru.getVar(key)           // valeur résolue (toutes sources, dynamiques comprises)
bru.getEnvVar(key)        // environnement actif
bru.setRuntimeVar(key, value) // variable runtime persistée (après la réponse : comme setVar)
uuid()                    // UUID v4
console.log(...)          // console de la réponse, section « Avant l'envoi »
```

- **Modèle** : le script ne modifie pas la requête. Il pose des variables, que l'URL, les headers et le body utilisent (`"id": "{{orderId}}"`). La requête est ensuite résolue à nouveau avec cette couche, par le même chemin que l'aperçu.
- **Priorité de la couche script** : au-dessus des variables de requête, sous rien (c'est la dernière couche).
- **Aperçu** : le script ne tourne pas pendant la frappe. Les variables qu'il pose avec un nom littéral (`bru.setVar("orderId", …)`) sont repérées dans son code : elles apparaissent « posée par le pré-script, calculée à l'envoi » (badge « pré-script » dans l'onglet Variables), sans alerte « non définie ». Un bouton « Exécuter » à côté du sélecteur lance le script seul ; le résultat (console, variables posées, requête obtenue) s'affiche dans le panneau de réponse, avec « Fermer » pour revenir à la réponse ; rien n'est envoyé, aucune variable runtime n'est gardée.
- **Erreur ou timeout** : l'envoi n'a pas lieu ni n'entre dans l'historique ; la réponse affiche « Échec », `PRE_SCRIPT_ERROR`, et ouvre la console (`SCRIPT_ERROR` / `SCRIPT_TIMEOUT`). Les lignes du pré-script y sont marquées « avant l'envoi ».
- **Génération de code** : avec « Remplacer les variables », le pré-script tourne aussi (sans garder de variable runtime) ; sinon `{{orderId}}` reste tel quel.
- **Envoi multiple** : le pré-script tourne pour chaque copie ; `bru.setVar` reste propre à la copie. `bru.setRuntimeVar` est refusé dans une rafale (ordre imprévisible).
- **Import/export** : les scripts `before-request` de Bruno sont importés et exportés tels quels ; un script qui modifie la requête (`req.setHeader`…) donne l'avertissement `PRE_SCRIPT_CHANGES_REQUEST` (à adapter : poser des variables). Les scripts Postman restent non convertis, comme les post-scripts (API `pm.*` non émulée) ; l'export Postman et OpenAPI le signale. Le format natif a un champ `preScript`.

---

## 4. Dossier synchronisé

### Principe : le dossier fait foi

Un workspace peut être **lié à un dossier**. Otter y écrit la collection en fichiers texte lisibles, et la relit quand les fichiers changent (après un `git pull`, un changement de branche, un merge, une édition à la main). Git n'est pas piloté par Otter.

- **Pour la collection d'un workspace lié, le dossier fait foi.** SQLite en est l'index local (arbre, recherche) et garde ce qui ne va jamais dans le dossier : historique, variables runtime, valeurs des secrets, onglets et brouillons non enregistrés.
- Il n'y a pas de conflit base/dossier : chaque modification faite dans Otter est écrite sur disque pendant la commande elle-même. Après un pull, seul le disque a pu changer : c'est lui qui est appliqué. Les conflits entre versions sont ceux de Git, et c'est Git qui les règle.

### Format sur disque (natif Otter, sans perte)

```
<dossier>/
  otter.yml                    # nom, version du format, ordre des dossiers racine
  environments/
    dev.yml                    # variables ; les secrets sont écrits vides (« secret: true »)
  <Dossier>/
    folder.yml                 # uid, variables, headers, ordre des enfants
    <Requête>.yml              # une requête par fichier, avec son uid
    <Sous-dossier>/…
```

- YAML stable : clés dans un ordre fixe, une ligne par header ou variable, pas de valeur par défaut écrite, fin de ligne `\n`, pour des diffs lisibles et des merges simples.
- **Identifiant stable** : chaque requête et chaque dossier porte un `uid` (UUID v7, nouvelle colonne `uid` sur `request` et `folder`, unique par workspace). L'identifiant entier reste la clé interne de la base ; seul le `uid` est écrit. Il permet de reconnaître une requête renommée ou déplacée (`git mv`, pull) au lieu d'une suppression suivie d'une création : elle garde son historique. Un `uid` en double (fichier copié à la main) : le premier fichier le garde, le second reçoit un nouveau `uid`, réécrit dans le fichier.
- Noms de fichiers dérivés des noms (caractères interdits remplacés) ; collisions suffixées. L'ordre vient de `folder.yml`, pas des noms.
- Ce qui n'est pas écrit : historique, variables runtime, valeurs des secrets, réglages réseau du workspace, état de session.
- Un `.gitignore` n'est pas nécessaire : rien de local n'est écrit dans le dossier.

### État de référence

Table `sync_file`, une ligne par fichier : chemin relatif, date de modification, taille, empreinte SHA-256 du contenu tel qu'Otter l'a écrit ou lu en dernier, `uid` de la requête ou du dossier. C'est l'état de la dernière synchronisation.

### Écriture

- Après chaque commande qui modifie la collection (enregistrer, créer, déplacer, renommer, supprimer, environnements), une synchronisation a lieu un instant après (les commandes rapprochées sont regroupées) : Otter réécrit les seuls fichiers qui changent, de façon atomique (fichier temporaire puis renommage), et met à jour `sync_file`.
- **Comparaison à trois** : chaque synchronisation compare, par `uid` (par chemin pour `otter.yml` et les environnements), l'état de référence, le disque et la base rendue en fichiers. Changé seulement dans la base : écrit. Changé sur le disque : appliqué à la base (le disque l'emporte, conflit signalé si la base avait changé aussi). Ce mécanisme unique couvre aussi la reprise après plantage (une modification enregistrée mais pas encore écrite est écrite au démarrage) et ce qui a changé pendant qu'Otter était fermé : pas de table `sync_pending`.

### Lecture

- **Au démarrage et à la liaison** : parcours du dossier en ne lisant que date et taille ; seuls les fichiers dont l'une a changé sont relus et leur empreinte recalculée. Quelques dizaines de millisecondes pour 10 000 fichiers.
- **Pendant que l'appli tourne** : surveillance des répertoires (fsnotify, un watch par répertoire, pas par fichier). Les événements sont regroupés environ 300 ms : un pull ou un changement de branche qui touche 500 fichiers devient un seul lot, appliqué dans une seule transaction, avec un seul `tree.changed` par dossier touché ; l'index FTS suit par ses triggers.
- **Pas d'écho** : un événement dont l'empreinte est celle qu'Otter vient d'écrire est ignoré. Une date changée avec la même empreinte (`touch`, branche au contenu identique) ne met à jour que la date.
- **Application d'un lot** : dossiers d'abord, puis requêtes. Un `uid` qui disparaît à un endroit et apparaît à un autre est un déplacement ; un `uid` qui disparaît est une suppression ; un nouveau `uid` est une création.
- Les changements sont **appliqués automatiquement**, sans demander, comme un éditeur de code pour un fichier sans modification en cours. Une notification discrète les résume (« 12 requêtes mises à jour, 2 ajoutées depuis le disque »).
- **Fichier illisible** (marqueurs de conflit Git, YAML invalide) : ignoré, signalé dans une bannière du workspace avec le chemin ; la base garde la dernière version valide ; le reste du lot est appliqué.

### Brouillons non enregistrés

Les onglets non enregistrés vivent dans la base (`workspace_session`), pas dans le dossier : un pull ou un changement de branche ne les fait jamais perdre.

| Après le changement sur disque | Comportement |
|---|---|
| La requête n'a pas changé | Rien, le brouillon reste. |
| La requête a changé | Bandeau sur l'onglet : « Prendre celle du disque » ou « Garder la mienne ». Rien n'est écrasé sans choix. Garder la sienne puis enregistrer réécrit le fichier (modification locale pour Git). |
| La requête n'existe plus | L'onglet devient une requête non enregistrée, avec ses modifications et un bandeau « Supprimée ailleurs » : l'enregistrer la recrée (choix du dossier), ou fermer l'onglet. |

- Si le disque revient à l'état de départ (retour sur la branche d'origine) avant un choix, le bandeau disparaît.
- « Prendre celle du disque » garde le brouillon écarté pendant la session : la notification propose « Annuler ».

### Liaison

- Workspace › Réglages › **Dossier synchronisé** : choisir un dossier.
  - Dossier vide (les entrées cachées comme `.git` ne comptent pas) : la collection y est écrite.
  - Dossier contenant une collection Otter (`otter.yml`) : elle remplace le contenu du workspace (après confirmation ; les valeurs secrètes sont gardées), ou crée un nouveau workspace (« Ouvrir un dossier… » dans le menu du workspace).
  - Dossier contenant d'autres fichiers : refusé (`SYNC_FOLDER_NOT_EMPTY`) ; choisir un sous-dossier vide du dépôt.
- Délier : le dossier reste tel quel, le workspace redevient local.
- Indicateur en bas de la barre latérale : « Synchronisé », « Fichiers à vérifier » ou « Non synchronisé » (dossier introuvable…), qui ouvre la page « Dossier synchronisé » : dossier, dernière synchronisation, fichiers illisibles, conflits, « Synchroniser maintenant », « Arrêter la synchronisation ».
- Notification dans la barre latérale quand des changements viennent du disque (« Depuis le disque : 1 ajoutée, 1 modifiée… »).
- Un dossier fait à la main sans `folder.yml` devient un dossier ; un fichier sans `uid` ou copié (même `uid`) en reçoit un ; un fichier est renommé d'après le nom qu'il contient.

---

## 5. Autres protocoles

Une requête a un **type** : `http` (défaut, v1), `graphql`, `websocket`, `sse`, `grpc` (nouvelle colonne `request.kind`). Le type se choisit à la création (menu « + ») et se voit dans l'arbre (badge à la place de la méthode). Variables, headers hérités, environnements, recherche, aperçu et dossier synchronisé s'appliquent à tous les types.

### GraphQL

- **Un type de body**, pas un type de requête : Body › GraphQL (la méthode passe à `POST` si elle était `GET`). La requête reste une requête HTTP : URL, headers hérités, variables, scripts, historique, envoi multiple, dossier synchronisé s'appliquent tels quels.
- Éditeur de requête (Monaco, langage GraphQL) et éditeur de variables (JSON, vérifié comme un body JSON), côte à côte, l'un sous l'autre sur un écran étroit. `{{variables}}` utilisables dans les deux. Pas de nom d'opération en 1.1 : un document à une opération (le cas courant).
- Envoi : `resolve` construit `{"query": …, "variables": …}` (variables écrites telles quelles : les nombres gardent leurs chiffres), `Content-Type: application/json` automatique ; l'aperçu, « Requête envoyée » et le code généré le montrent. Variables qui ne sont pas du JSON : envoyées telles quelles, avertissement `GRAPHQL_VARIABLES_INVALID`.
- Schéma : « Récupérer le schéma » envoie la requête d'introspection comme la requête elle-même (headers, authentification, pré-script, réseau), sans historique ; la réponse est gardée en cache par requête (table `graphql_schema`, jamais synchronisée). Complétion, survol et vérifications dans l'éditeur (graphql-language-service, chargé seulement pour un body GraphQL) ; sans schéma, seule la syntaxe est vérifiée ; un `{{variable}}` n'est jamais signalé. Explorateur du schéma en panneau latéral (racines, puis chaque type, filtre).
- Formater (Ctrl+B) : la requête (graphql-js) et les variables (JSON) ; une requête avec des commentaires ou des `{{variables}}` est laissée telle quelle.
- Import/export : body GraphQL de Postman et Bruno lus et écrits comme tels ; OpenAPI exporte un body JSON ; format natif et dossier synchronisé gardent les variables.

### WebSocket

- URL `ws://` / `wss://`, headers de la poignée de main (résolus comme en HTTP), sous-protocoles.
- **Connecter / Déconnecter** ; un éditeur de message (texte ou JSON, variables résolues à l'envoi) et **Envoyer** ; messages enregistrés dans la requête, réutilisables.
- Fil des messages envoyés et reçus, horodatés, filtrables, chaque message ouvrable (JSON formaté).
- Pas d'historique persistant des messages en 1.1 : le fil vit le temps de la connexion.

### SSE

- Requête HTTP (GET par défaut) avec `Accept: text/event-stream`.
- **Se connecter / Arrêter** ; fil des événements (`event`, `id`, `data`, horodatage), chaque donnée ouvrable ; reconnexion non automatique.
- Les headers de réponse et le statut s'affichent comme en HTTP.

### gRPC

- Méthodes découvertes par **réflexion serveur** ou à partir de **fichiers `.proto`** choisis (avec leurs chemins d'import), compilés en Go sans `protoc` (`github.com/bufbuild/protocompile`).
- Choix du service et de la méthode ; message en JSON (exemple généré depuis le schéma) ; métadonnées = headers hérités.
- Appels **unaires**, **streaming serveur**, **client** et **bidirectionnel** (fil des messages comme en WebSocket).
- TLS et certificats client repris des réglages réseau du workspace.
- Statut gRPC, métadonnées de réponse et trailers affichés.

---

## 6. Données

Migrations ajoutées (append-only) :

- `request.pre_script TEXT NOT NULL DEFAULT ''`
- `request.kind TEXT NOT NULL DEFAULT 'http'` et les colonnes propres aux types (`graphql_variables`, `operation_name`, `ws_messages` en JSON, `grpc_target` en JSON…), précisées à l'étape correspondante.
- `request.uid` et `folder.uid` (UUID v7, remplis pour l'existant), `workspace_sync` (`workspace_id`, `path`), et `sync_file` (état de référence), pour le dossier synchronisé.

Format natif d'export (`otter`) : version 2, qui ajoute ces champs ; la version 1 reste lue.

---

## 7. Plan de réalisation

Chaque étape se termine par une appli qui compile, des tests qui passent, une vérification dans l'appli et une version publiable.

1. **Variables dynamiques** : couche dynamique dans `resolve`, aperçu, envoi, envoi multiple, codegen, alias à l'import.
2. **Script pre-request** : colonne, onglet Scripts, API `req`/`bru`, couche script, exécution dans l'aperçu, console, import/export Postman et Bruno.
3. **Dossier synchronisé** : format YAML et ses tests aller-retour, écriture à chaque commande, surveillance et relecture, conflits, liaison et indicateur.
4. **GraphQL** : type de requête, éditeurs, envoi, introspection, autocomplétion, import/export.
5. **SSE** : connexion en flux, fil des événements.
6. **WebSocket** : connexion, messages, fil.
7. **gRPC** : réflexion et `.proto`, appels unaires puis streaming.
