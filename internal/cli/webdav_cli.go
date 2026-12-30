package cli

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/davsync"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// WebDAV, S3, GitHub, Azure Blob and Google Drive sync from the terminal: what Settings › Sync does, through
// the same davsync.Configure, Now, Off and Dismiss. One backend is on at a time.

const webdavUsage = `usage:
  magpie webdav                           whether sync is on, where to, and how the last sync went
  magpie webdav on <address> [user=…] [user-agent=…] [keys=no] [agents=no] [library=no]
                                          keep providers, settings, profiles, agents' models and the library
                                          the same on every computer through a WebDAV folder (a folder named
                                          magpie is made in it), and sync at once; asks for the password
                                          (with a user) and the passphrase
  magpie webdav set k=v…                  change it: address, user, user-agent, providers, settings, profiles, keys,
                                          agents, library, skills, mcp, memory, usage, sign-ins, artifacts, agent-settings,
                                          provider-settings-here (yes|no); password= and passphrase= ask for a new one
  magpie webdav now                       sync now (the gateway also syncs by itself while it runs: see auto)
  magpie webdav preview                   what syncing now would change, here and on the server; nothing is changed
  magpie webdav undo-sync [anyway]        put back what the last sync brought in, on this computer only
  magpie webdav auto off|3|15|30|60|360|720
                                          how often the gateway syncs by itself, in minutes (or 1h|6h|12h); off: only when asked
  magpie webdav usage-days 90|365|all
                                          how many days of this computer's usage the server keeps, where usage syncs
  magpie webdav page-size 32|128|512|1024
                                          how many MB a version of an Artifacts page may have to sync, where artifacts sync
  magpie webdav follow on|off             on: this computer takes the server's setup on every sync and sends
                                          none of its own; a change made here is replaced, a copy kept in the
                                          sync folder. off: both ways, as before
  magpie webdav restore                   make this computer's setup the server's; what is here is kept first
  magpie webdav undo                      put back what the last restore replaced
  magpie webdav upload                    put this computer's setup over a server file that isn't a backup
                                          (empty, cut short, another app's); the server's is kept first
  magpie webdav dismiss                   clear what the last sync said it replaced
  magpie webdav take <computer>           take the sign-ins another computer keeps on the server (sign-ins-park);
                                          that computer lets go of them at its next sync, so take them only from
                                          one that is gone or no longer used
  magpie webdav forget <id>…              remove the settings of a subscription not signed in here (its model picks),
                                          here and, as they sync, on the other computers; no sign-in is touched
  magpie webdav update-plugin <name>      take the newer version of a plugin that came from another computer and
                                          was changed on this one; the changed files are kept in the sync folder
  magpie webdav off                       turn it off; the file on the server stays

  passphrase  the same on every computer: the file is sealed with it on this one, and the server only
              ever sees it sealed. Keep it: without it the file can't be opened. Never the password:
              the server is sent that
  password    asked for, unechoed, never given on the command line, as the passphrase isn't. The one saved
              is only sent to the server and user it was given for: change either and it is asked for
              again; user= alone for a server that asks for no sign-in. An app password where the server
              has them
  user-agent  the app's name, for a server that takes a password only from the app it was made for
              (data.cstcloud.cn): user-agent=Zotero/8.0 for one made for Zotero. None is Go's own;
              user-agent= alone takes it away
  keys        no: providers go without their API keys, and each computer keeps its own
  providers, settings, profiles, agents, library, memory
              no: that part stays as it is on each computer, never brought in nor sent up; e.g.
              providers=no settings=no profiles=no agents=no syncs only the library and memory
  skills, mcp no: the library's skills or MCP servers stay as they are on this computer, and the
              server's go on as they were for the others (a Linux and a Windows computer, each with
              servers of its own)
  usage       yes: this computer's usage goes up too, a file a day, sealed, and the Usage page counts
              the other computers' that share theirs, each named
  session-titles
              yes: with usage, the titles of its sessions too, so the others can say which session a
              request was. A title can quote what you wrote: keys and personal data found in it are
              masked first. no: the titles shared before are deleted at the next sync. Off unless
              set, and set on each computer
  sign-ins    yes: the subscriptions' accounts and the plugins' sign-ins go too, sealed with the
              passphrase, so a computer that syncs is signed in without signing in again. Off unless
              set. Anyone with the passphrase and the server's file can use those accounts. An account
              used on two computers may be signed out on one when the other renews it
  sign-ins-except
              the subscriptions whose sign-ins stay on this computer, by id (claude,codex): theirs
              here never go up, the server's never come in, and nothing here is taken away;
              none: every one syncs
  sign-ins-park
              yes: the sign-ins that can't be copied (a plugin whose token changes each time it is
              renewed) are kept on the server for this computer alone. Another computer is offered
              them and takes them only when asked (take); this computer lets go of them at its next
              sync. Off unless set, and set on each computer
  artifacts   yes: the Artifacts pages go too, every version of each, sealed with the passphrase, and
              the other computers' come in. What a page has beside its versions (its data, comments,
              permissions and shared link) stays on its own computer, and so does a version of more
              than 32 MB. A page deleted on one computer goes from the others too; one with data or a
              shared link there is archived instead. Off unless set, and set on each computer
  agent-settings
              yes: the agents' own settings go too: Claude Code's settings.json, Codex's config.toml,
              Pi's settings.json and omp's config.yml, key by key. Never a key, token or account, magpie's own entries,
              the models or the Library's; each computer keeps what it has, a file copied aside before
              it is written. Off unless set, and set on each computer
  provider-settings-here
              yes: only the providers' list and their keys sync; each provider's settings (models,
              routing, limits, headers, proxy, prices, on or off) stay on this computer. A key's URLs
              go with it. A provider new here comes with the settings it was made with. Off unless
              set, and set on each computer
  first sync  on a computer that had its own setup, each part that differs becomes the server's; what
              was here is kept in the sync folder beside magpie's files, and magpie webdav says so
  moving      magpie webdav on with S3 sync on moves sync to the folder; the bucket, endpoint, access key
              and secret are kept, and magpie s3 on alone moves back to them

  Piped in, the password (when asked) is the first line of stdin and the passphrase the next.
  An S3-compatible bucket instead: magpie s3 help. An Azure Blob container: magpie azure help.

  e.g. magpie webdav on https://dav.jianguoyun.com/dav/ user=me@example.com
       magpie webdav set agents=no library=no
`

const s3Usage = `usage:
  magpie s3                               whether sync is on, where to, and how the last sync went
  magpie s3 on s3://<bucket>[/<prefix>] access-key-id=… [endpoint=…] [region=…] [path-style=yes]
               [user-agent=…] [keys=no] [agents=no] [library=no]
                                          keep providers, settings, profiles, agents' models and the library
                                          the same on every computer through an S3-compatible bucket (AWS S3,
                                          Cloudflare R2, Backblaze B2, MinIO, a NAS…), in <prefix>/magpie/,
                                          and sync at once; asks for the secret and the passphrase
  magpie s3 set k=v…                      change it: address, bucket, prefix, endpoint, region, access-key-id,
                                          path-style, user-agent, providers, settings, profiles, keys, agents, library,
                                          skills, mcp, memory, usage, sign-ins, artifacts, agent-settings, provider-settings-here (yes|no);
                                          secret= and passphrase= ask for a new one
  magpie s3 now                           sync now (the gateway also syncs by itself while it runs: see auto)
  magpie s3 preview                       what syncing now would change, here and on the server; nothing is changed
  magpie s3 undo-sync [anyway]            put back what the last sync brought in, on this computer only
  magpie s3 auto off|3|15|30|60|360|720   how often the gateway syncs by itself, in minutes (or 1h|6h|12h); off: only when asked
  magpie s3 usage-days 90|365|all         how many days of this computer's usage the server keeps, where usage syncs
  magpie s3 page-size 32|128|512|1024     how many MB a version of an Artifacts page may have to sync, where artifacts sync
  magpie s3 follow on|off                 on: this computer takes the server's setup on every sync and sends
                                          none of its own; a change made here is replaced, a copy kept in the
                                          sync folder. off: both ways, as before
  magpie s3 restore                       make this computer's setup the server's; what is here is kept first
  magpie s3 undo                          put back what the last restore replaced
  magpie s3 upload                        put this computer's setup over a bucket file that isn't a backup
                                          (empty, cut short, another app's); the bucket's is kept first
  magpie s3 dismiss                       clear what the last sync said it replaced
  magpie s3 take <computer>               take the sign-ins another computer keeps on the server (sign-ins-park);
                                          that computer lets go of them at its next sync, so take them only from
                                          one that is gone or no longer used
  magpie s3 forget <id>…                  remove the settings of a subscription not signed in here (its model picks),
                                          here and, as they sync, on the other computers; no sign-in is touched
  magpie s3 update-plugin <name>          take the newer version of a plugin that came from another computer and
                                          was changed on this one; the changed files are kept in the sync folder
  magpie s3 off                           turn it off; the file in the bucket stays

  endpoint    the server, https://…; none is AWS. R2: https://<account>.r2.cloudflarestorage.com
  region      none is us-east-1, or auto on R2; AWS says which when it is another
  path-style  yes: the bucket in the path (https://host/bucket/…), as MinIO and most servers of your
              own want; no: in the host name (https://bucket.host/…). Always yes for an IP address
  user-agent  the app's name, for a server that takes a key only from the app it was made for
              (s3.cstcloud.cn): user-agent=rclone/v1.71.0 for a key made for Rclone. None is Go's
              own; user-agent= alone takes it away
  passphrase  the same on every computer: the file is sealed with it on this one, and the server only
              ever sees it sealed. Keep it: without it the file can't be opened. Never the secret
  secret      the access key's, asked for, unechoed, never given on the command line. The one saved is
              only used with the endpoint and access key it was given for: change either and it is asked
              for again
  keys        no: providers go without their API keys, and each computer keeps its own
  providers, settings, profiles, agents, library, memory
              no: that part stays as it is on each computer, never brought in nor sent up
  skills, mcp no: the library's skills or MCP servers stay as they are on this computer, and the
              server's go on as they were for the others (a Linux and a Windows computer, each with
              servers of its own)
  usage       yes: this computer's usage goes up too, a file a day, sealed, and the Usage page counts
              the other computers' that share theirs, each named
  session-titles
              yes: with usage, the titles of its sessions too, so the others can say which session a
              request was. A title can quote what you wrote: keys and personal data found in it are
              masked first. no: the titles shared before are deleted at the next sync. Off unless
              set, and set on each computer
  sign-ins    yes: the subscriptions' accounts and the plugins' sign-ins go too, sealed with the
              passphrase, so a computer that syncs is signed in without signing in again. Off unless
              set. Anyone with the passphrase and the server's file can use those accounts. An account
              used on two computers may be signed out on one when the other renews it
  sign-ins-except
              the subscriptions whose sign-ins stay on this computer, by id (claude,codex): theirs
              here never go up, the server's never come in, and nothing here is taken away;
              none: every one syncs
  sign-ins-park
              yes: the sign-ins that can't be copied (a plugin whose token changes each time it is
              renewed) are kept on the server for this computer alone. Another computer is offered
              them and takes them only when asked (take); this computer lets go of them at its next
              sync. Off unless set, and set on each computer
  artifacts   yes: the Artifacts pages go too, every version of each, sealed with the passphrase, and
              the other computers' come in. What a page has beside its versions (its data, comments,
              permissions and shared link) stays on its own computer, and so does a version of more
              than 32 MB. A page deleted on one computer goes from the others too; one with data or a
              shared link there is archived instead. Off unless set, and set on each computer
  agent-settings
              yes: the agents' own settings go too: Claude Code's settings.json, Codex's config.toml,
              Pi's settings.json and omp's config.yml, key by key. Never a key, token or account, magpie's own entries,
              the models or the Library's; each computer keeps what it has, a file copied aside before
              it is written. Off unless set, and set on each computer
  provider-settings-here
              yes: only the providers' list and their keys sync; each provider's settings (models,
              routing, limits, headers, proxy, prices, on or off) stay on this computer. A key's URLs
              go with it. A provider new here comes with the settings it was made with. Off unless
              set, and set on each computer
  moving      magpie s3 on with WebDAV sync on moves sync to the bucket; the WebDAV address, user and
              password are kept, and magpie webdav on alone moves back to them

  Piped in, the secret (when asked) is the first line of stdin and the passphrase the next.
  A WebDAV folder instead: magpie webdav help.

  e.g. magpie s3 on s3://my-bucket/magpie endpoint=https://<account>.r2.cloudflarestorage.com access-key-id=…
       magpie s3 on s3://backups endpoint=http://nas.local:9000 path-style=yes access-key-id=…
`

const azureUsage = `usage:
  magpie azure                            whether sync is on, where to, and how the last sync went
  magpie azure on https://<account>.blob.core.windows.net/<container>[/<prefix>] [keys=no] [agents=no] [library=no]
                                          keep providers, settings, profiles, agents' models and the library
                                          the same on every computer through an Azure Blob Storage container,
                                          in <prefix>/magpie/, and sync at once; asks for a SAS token (or the
                                          account key) and the passphrase
  magpie azure set k=v…                   change it: address, prefix, endpoint, providers, settings, profiles, keys,
                                          agents, library, skills, mcp, memory, usage, sign-ins, artifacts, agent-settings,
                                          provider-settings-here (yes|no); secret= and passphrase= ask for a new one
  magpie azure now                        sync now (the gateway also syncs by itself while it runs: see auto)
  magpie azure preview                    what syncing now would change, here and on the server; nothing is changed
  magpie azure undo-sync [anyway]         put back what the last sync brought in, on this computer only
  magpie azure auto off|3|15|30|60|360|720
                                          how often the gateway syncs by itself, in minutes (or 1h|6h|12h); off: only when asked
  magpie azure usage-days 90|365|all
                                          how many days of this computer's usage the server keeps, where usage syncs
  magpie azure page-size 32|128|512|1024
                                          how many MB a version of an Artifacts page may have to sync, where artifacts sync
  magpie azure follow on|off              on: this computer takes the server's setup on every sync and sends
                                          none of its own. off: both ways, as before
  magpie azure restore                    make this computer's setup the server's; what is here is kept first
  magpie azure undo                       put back what the last restore replaced
  magpie azure upload                     put this computer's setup over a blob that isn't a backup (empty,
                                          cut short, another app's); the container's is kept first
  magpie azure dismiss                    clear what the last sync said it replaced
  magpie azure take <computer>            take the sign-ins another computer keeps on the server (sign-ins-park);
                                          that computer lets go of them at its next sync, so take them only from
                                          one that is gone or no longer used
  magpie azure forget <id>…               remove the settings of a subscription not signed in here (its model picks),
                                          here and, as they sync, on the other computers; no sign-in is touched
  magpie azure update-plugin <name>       take the newer version of a plugin that came from another computer and
                                          was changed on this one; the changed files are kept in the sync folder
  magpie azure off                        turn it off; the file in the container stays

  address     the container's URL, as the Azure portal gives it (Storage account › Containers › the
              container › Properties), without the SAS token; azure://<account>/<container>[/<prefix>]
              is the same
  endpoint    the storage account's Blob service, when it isn't https://<account>.blob.core.windows.net:
              another Azure cloud's, or the emulator's (http://127.0.0.1:10000/devstoreaccount1)
  secret      asked for, unechoed, never given on the command line: a SAS token for the container
              with Read, Add, Create, Write, Delete and List (the whole SAS URL is taken too), or the
              storage account's key. The one saved is only used with the storage account it was given
              for. A SAS token stops working when it expires: make a new one and secret= alone
  passphrase  the same on every computer: the file is sealed with it on this one, and Azure only ever
              sees it sealed. Keep it: without it the file can't be opened. Never the secret
  keys, providers, settings, profiles, agents, library, memory, skills, mcp, usage, session-titles,
  sign-ins, sign-ins-except, sign-ins-park, artifacts, agent-settings, provider-settings-here
              as for magpie s3 (magpie s3 help)
  moving      magpie azure on with another kind of sync on moves sync to the container; the other's
              settings are kept, and its own on alone moves back to them

  Piped in, the secret (when asked) is the first line of stdin and the passphrase the next.

  e.g. magpie azure on https://myaccount.blob.core.windows.net/magpie-sync
`

const driveUsage = `usage:
  magpie drive                            whether sync is on, where to, and how the last sync went
  magpie drive on [folder=…] [keys=no] [agents=no] [library=no]
                                          keep providers, settings, profiles, agents' models and the library
                                          the same on every computer through Google Drive, in My Drive/
                                          <folder>/magpie/, and sync at once; signs in with Google in the
                                          browser, and asks for the passphrase
  magpie drive set k=v…                   change it: folder, providers, settings, profiles, keys, agents,
                                          library, skills, mcp, memory, usage, sign-ins, artifacts, agent-settings,
                                          provider-settings-here (yes|no); sign-in= signs in again
  magpie drive now                        sync now (the gateway also syncs by itself while it runs: see auto)
  magpie drive preview                    what syncing now would change, here and on the server; nothing is changed
  magpie drive undo-sync [anyway]         put back what the last sync brought in, on this computer only
  magpie drive auto off|3|15|30|60|360|720
                                          how often the gateway syncs by itself, in minutes (or 1h|6h|12h); off: only when asked
  magpie drive usage-days 90|365|all
                                          how many days of this computer's usage the server keeps, where usage syncs
  magpie drive page-size 32|128|512|1024
                                          how many MB a version of an Artifacts page may have to sync, where artifacts sync
  magpie drive follow on|off              on: this computer takes the server's setup on every sync and sends
                                          none of its own. off: both ways, as before
  magpie drive restore                    make this computer's setup the server's; what is here is kept first
  magpie drive undo                       put back what the last restore replaced
  magpie drive upload                     put this computer's setup over a file that isn't a backup (empty,
                                          cut short, another app's); Drive's is kept first
  magpie drive dismiss                    clear what the last sync said it replaced
  magpie drive take <computer>            take the sign-ins another computer keeps on the server (sign-ins-park);
                                          that computer lets go of them at its next sync, so take them only from
                                          one that is gone or no longer used
  magpie drive forget <id>…               remove the settings of a subscription not signed in here (its model picks),
                                          here and, as they sync, on the other computers; no sign-in is touched
  magpie drive update-plugin <name>       take the newer version of a plugin that came from another computer and
                                          was changed on this one; the changed files are kept in the sync folder
  magpie drive off                        turn it off; the file in Google Drive stays

  folder      a folder in My Drive, made when it isn't there (a/b for one in another); none: My Drive
              itself. gdrive://<email>/<folder> is the same, for the account signed in with
  sign-in     Google's page in the browser, on this computer: magpie may see and change only the files
              it makes, never the rest of the Drive. The one saved is only used with the Google account
              it was made with. Google ends it when its password changes or access is removed (Google
              Account › Security › Third-party connections): sign-in= alone signs in again
  passphrase  the same on every computer: the file is sealed with it on this one, and Google only ever
              sees it sealed. Keep it: without it the file can't be opened
  keys, providers, settings, profiles, agents, library, memory, skills, mcp, usage, session-titles,
  sign-ins, sign-ins-except, sign-ins-park, artifacts, agent-settings, provider-settings-here
              as for magpie s3 (magpie s3 help)
  moving      magpie drive on with another kind of sync on moves sync to Google Drive; the other's
              settings are kept, and its own on alone moves back to them

  Each computer signs in with Google itself: a setup text carries no sign-in.
  Piped in, the passphrase (when asked) is the first line of stdin.

  e.g. magpie drive on folder=Backups
`

const githubUsage = `usage:
  magpie github                           whether sync is on, where to, and how the last sync went
  magpie github on github://owner/repo[/folder] [branch=…] [keys=no] [agents=no] [library=no]
                                          keep the encrypted setup in an existing GitHub repository; asks for a token and passphrase
  magpie github set k=v…                  change it: address, branch, commit-as, providers, settings, profiles, keys, agents,
                                          library, skills, mcp, memory, usage, sign-ins, artifacts, agent-settings, provider-settings-here (yes|no)
  magpie github now                       sync now
  magpie github preview                   what syncing now would change, here and on the server; nothing is changed
  magpie github undo-sync [anyway]        put back what the last sync brought in, on this computer only
  magpie github auto off|3|15|30|60|360|720
                                          how often the gateway syncs by itself, in minutes (or 1h|6h|12h)
  magpie github usage-days 90|365|all
                                          how many days of this computer's usage the server keeps, where usage syncs
  magpie github page-size 32|128|512|1024
                                          how many MB a version of an Artifacts page may have to sync, where artifacts sync
  magpie github follow on|off             on: this computer takes the repository's setup and sends none of its own
  magpie github restore                   make this computer's setup the repository's; what is here is kept first
  magpie github undo                       put back what the last restore replaced
  magpie github upload                     put this computer's setup over a repository file that isn't a backup; the old file is kept first
  magpie github dismiss                   clear what the last sync said it replaced
  magpie github take <computer>           take the sign-ins another computer keeps on the server (sign-ins-park);
                                          that computer lets go of them at its next sync, so take them only from
                                          one that is gone or no longer used
  magpie github forget <id>…              remove the settings of a subscription not signed in here (its model picks),
                                          here and, as they sync, on the other computers; no sign-in is touched
  magpie github update-plugin <name>      take the newer version of a plugin that came from another computer and
                                          was changed on this one; the changed files are kept in the sync folder
  magpie github off                       turn it off; the encrypted file and its commit history stay

  token      asked for, unechoed, and saved only for this repository. It needs
             Contents read and write permission. The repository must already
             exist and be private.
             The first sync initializes an empty repository's default branch;
             other branches must already exist.
  passphrase the same on every computer; GitHub only ever receives the sealed file.
  commit-as  who the sync's commits are by, as "name <email>"; default: ` + davsync.DefaultCommitName + `,
             so they count in no one's contributions. A GitHub App's bot:
             "<slug>[bot] <<app id>+<slug>[bot]@users.noreply.github.com>". The token still writes
  sign-ins   yes: the subscriptions' accounts and the plugins' sign-ins go too, sealed with the
             passphrase. Off unless set
  sign-ins-except
             the subscriptions whose sign-ins stay on this computer, by id (claude,codex)
  sign-ins-park
             yes: the sign-ins that can't be copied are kept on the server for this computer
             alone, for another to take when asked (take). Off unless set
  artifacts  yes: the Artifacts pages go too, every version of each; their data, comments, permissions and
             shared links stay on their own computer. Off unless set, and set on each computer
  agent-settings
             yes: the agents' own settings go too (Claude Code, Codex, Pi, omp), without keys, models or
             magpie's own entries. Off unless set
  provider-settings-here
             yes: only the providers' list and keys sync; each provider's settings stay on this computer
  providers, settings, profiles, agents, library, memory
             no: that part stays as it is on each computer, never brought in nor sent up
  skills, mcp
             no: the library's skills or MCP servers stay as they are on this computer, and the
             server's go on as they were for the others
`

// syncKind is magpie webdav's, magpie s3's, magpie github's, magpie
// azure's or magpie drive's server.
type syncKind struct {
	name, cmd, usage string
}

var (
	webdavKind = syncKind{"WebDAV", "webdav", webdavUsage}
	s3Kind     = syncKind{"S3", "s3", s3Usage}
	githubKind = syncKind{"GitHub", "github", githubUsage}
	azureKind  = syncKind{"Azure", "azure", azureUsage}
	driveKind  = syncKind{"Drive", "drive", driveUsage}
)

func (k syncKind) turnOn() string {
	if k.cmd == "s3" {
		return "magpie s3 on s3://<bucket>[/<prefix>] access-key-id=… [endpoint=…] turns it on"
	}
	if k.cmd == "github" {
		return "magpie github on github://<owner>/<repo>[/<folder>] turns it on"
	}
	if k.cmd == "azure" {
		return "magpie azure on https://<account>.blob.core.windows.net/<container> turns it on"
	}
	if k.cmd == "drive" {
		return "magpie drive on [folder=…] turns it on"
	}
	return "magpie webdav on <address> [user=…] turns it on"
}

// webdavCmd is magpie webdav ….
func webdavCmd(args []string) error { return syncCmd(webdavKind, args) }

// s3Cmd is magpie s3 ….
func s3Cmd(args []string) error { return syncCmd(s3Kind, args) }

// githubCmd is magpie github ….
func githubCmd(args []string) error { return syncCmd(githubKind, args) }

// azureCmd is magpie azure ….
func azureCmd(args []string) error { return syncCmd(azureKind, args) }

// driveCmd is magpie drive ….
func driveCmd(args []string) error {
	// a build without magpie's Google client has no Google Drive to turn
	// on; one turned on by another build can still be shown and turned off
	if !davsync.GDriveAvailable() {
		c, ok := davsync.Load()
		on := ok && c.GDrive()
		if len(args) == 0 || args[0] == "show" || args[0] == "off" {
			if !on {
				return errors.New("this build of magpie can't sign in to Google Drive: it has no Google client")
			}
		} else if args[0] != "help" && args[0] != "-h" && args[0] != "--help" {
			return errors.New("this build of magpie can't sign in to Google Drive: it has no Google client")
		}
	}
	return syncCmd(driveKind, args)
}

func syncCmd(k syncKind, args []string) error {
	err := syncRun(k, args)
	if err == nil {
		return nil
	}
	if how := userAgentHow(err.Error()); how != "" {
		return fmt.Errorf("%w%s", err, how)
	}
	return err
}

// userAgentHow is the command that sets the app's name, for a sync's error
// that asks for one; "" for every other.
func userAgentHow(said string) string {
	if kind := davsync.AppRefused(said); kind != "" {
		return " (here: magpie " + kind + " set user-agent=…)"
	}
	return ""
}

func syncRun(k syncKind, args []string) error {
	// --help after a command says how it is used and does nothing: off
	// --help turned sync off
	if len(args) > 1 && slices.ContainsFunc(args[1:], func(a string) bool { return a == "-h" || a == "--help" }) {
		fmt.Print(k.usage)
		return nil
	}
	if len(args) == 0 {
		return syncShow(k)
	}
	switch args[0] {
	case "show", "now", "restore", "undo", "preview", "upload", "dismiss", "off":
		if len(args) > 1 {
			return fmt.Errorf("magpie %s %s takes nothing after it, not %q", k.cmd, args[0], args[1])
		}
	}
	switch args[0] {
	case "show":
		return syncShow(k)
	case "on":
		return syncSet(k, args[1:], true)
	case "set":
		return syncSet(k, args[1:], false)
	case "now":
		return syncNow(k)
	case "auto":
		if len(args) != 2 {
			return fmt.Errorf("magpie %s auto off|3|15|30|60|360|720", k.cmd)
		}
		m, ok := parseSyncAutoArg(args[1])
		if !ok {
			return fmt.Errorf("magpie %s auto off|3|15|30|60|360|720, not %q", k.cmd, args[1])
		}
		if err := davsync.SetAuto(m); err != nil {
			return err
		}
		return syncShow(k)
	case "usage-days": // how many days of this computer's usage the server keeps (#8034)
		if len(args) != 2 {
			return fmt.Errorf("magpie %s usage-days 90|365|all", k.cmd)
		}
		days, ok := parseUsageDaysArg(args[1])
		if !ok {
			return fmt.Errorf("magpie %s usage-days 90|365|all, not %q", k.cmd, args[1])
		}
		if err := davsync.SetUsageDays(days); err != nil {
			return err
		}
		return syncShow(k)
	case "page-size": // how big a version of an Artifacts page may be to sync (Sn0wl3r0ker on X)
		if len(args) != 2 {
			return fmt.Errorf("magpie %s page-size 32|128|512|1024", k.cmd)
		}
		mb, err := strconv.Atoi(args[1])
		if err != nil || !slices.Contains(davsync.PageMBChoices, mb) {
			return fmt.Errorf("magpie %s page-size 32|128|512|1024, not %q", k.cmd, args[1])
		}
		if err := davsync.SetPageMB(mb); err != nil {
			return err
		}
		return syncShow(k)
	case "follow":
		if len(args) != 2 || args[1] != "on" && args[1] != "off" {
			return fmt.Errorf("magpie %s follow on|off", k.cmd)
		}
		if err := davsync.SetFollowServer(args[1] == "on"); err != nil {
			if errors.Is(err, davsync.ErrOff) {
				return fmt.Errorf("%s sync is off: %s", k.name, k.turnOn())
			}
			return err
		}
		return syncShow(k)
	case "restore", "undo":
		if _, ok := davsync.Load(); !ok {
			return fmt.Errorf("%s sync is off: %s", k.name, k.turnOn())
		}
		var parts []string
		var err error
		if args[0] == "restore" {
			parts, err = davsync.Restore(context.Background())
		} else {
			parts, err = davsync.Undo()
		}
		if err != nil {
			return err
		}
		if len(parts) == 0 {
			fmt.Println("nothing differed: nothing was replaced")
		} else if args[0] == "restore" {
			fmt.Printf("restored from the server: %s; what was here is kept, and magpie %s undo puts it back\n", strings.Join(parts, ", "), k.cmd)
		} else {
			fmt.Printf("put back: %s\n", strings.Join(parts, ", "))
		}
		return nil
	case "preview":
		if _, ok := davsync.Load(); !ok {
			return fmt.Errorf("%s sync is off: %s", k.name, k.turnOn())
		}
		p, err := davsync.Preview(context.Background())
		if err != nil {
			return err
		}
		printPlan(p, k)
		return nil
	case "undo-sync":
		if _, ok := davsync.Load(); !ok {
			return fmt.Errorf("%s sync is off: %s", k.name, k.turnOn())
		}
		force := len(args) == 2 && args[1] == "anyway"
		if len(args) > 2 || len(args) == 2 && !force {
			return fmt.Errorf("magpie %s undo-sync [anyway]", k.cmd)
		}
		parts, err := davsync.UndoSync(force)
		var since *davsync.ChangedSince
		if errors.As(err, &since) {
			return fmt.Errorf("%s changed here since that sync: magpie %s undo-sync anyway puts back what was there before it, a copy of now kept first", partNames(since.Parts), k.cmd)
		}
		if err != nil {
			return err
		}
		fmt.Printf("put back as before the last sync, on this computer only: %s\n", partNames(parts))
		return nil
	case "upload":
		if _, ok := davsync.Load(); !ok {
			return fmt.Errorf("%s sync is off: %s", k.name, k.turnOn())
		}
		if err := davsync.Upload(context.Background()); err != nil {
			return err
		}
		fmt.Println("this computer's setup is on the server now; what was there is kept in the sync folder")
		return nil
	case "dismiss":
		if err := davsync.Dismiss(); err != nil {
			return err
		}
		return syncShow(k)
	case "take": // the sign-ins another computer keeps on the server (plugins#2476)
		if len(args) != 2 {
			return fmt.Errorf("magpie %s take <computer>: the computer's id, or its name, as magpie %s shows", k.cmd, k.cmd)
		}
		if _, ok := davsync.Load(); !ok {
			return fmt.Errorf("%s sync is off: %s", k.name, k.turnOn())
		}
		id := args[1]
		var named []string
		for _, p := range davsync.Status().Parked {
			if p.Computer == id {
				named = []string{id}
				break
			}
			if strings.EqualFold(p.Name, id) {
				named = append(named, p.Computer)
			}
		}
		switch len(named) {
		case 0:
			return fmt.Errorf("no sign-ins are kept on the server for %q: magpie %s shows the ones that are", id, k.cmd)
		case 1:
			id = named[0]
		default:
			return fmt.Errorf("more than one computer is named %q: give its id (%s)", id, strings.Join(named, ", "))
		}
		res, err := davsync.TakeParked(context.Background(), id)
		if err != nil {
			return err
		}
		fmt.Printf("signed in here: %d added, %d renewed, %d kept as they were\n", res.Added, res.Updated, res.Kept)
		return syncShow(k)
	case "forget": // the settings of subscriptions not signed in here (CyberCaius on Discord)
		if len(args) < 2 {
			return fmt.Errorf("magpie %s forget <id>…: the subscriptions not signed in here, as magpie %s shows them", k.cmd, k.cmd)
		}
		if _, ok := davsync.Load(); !ok {
			return fmt.Errorf("%s sync is off: %s", k.name, k.turnOn())
		}
		here := davsync.Status().SignIn
		for _, id := range args[1:] {
			if !slices.Contains(here, id) {
				return fmt.Errorf("%q isn't a subscription the synced settings use with no sign-in here: magpie %s shows the ones that are", id, k.cmd)
			}
		}
		if err := davsync.ForgetPicks(args[1:]); err != nil {
			return err
		}
		fmt.Println("settings removed:", strings.Join(args[1:], ", "))
		if err := davsync.SyncNow(context.Background()); err != nil {
			return err
		}
		return syncShow(k)
	case "update-plugin": // one changed here with a newer version waiting (cheez_ai on X)
		if len(args) != 2 {
			return fmt.Errorf("magpie %s update-plugin <name>: the plugin, as magpie %s shows it", k.cmd, k.cmd)
		}
		if _, ok := davsync.Load(); !ok {
			return fmt.Errorf("%s sync is off: %s", k.name, k.turnOn())
		}
		var ids []string
		if p := davsync.Status().Plugins; p != nil {
			for _, e := range p.Edited {
				if e.ID == args[1] || e.Name == args[1] {
					ids = append(ids, e.ID)
				}
			}
		}
		switch len(ids) {
		case 0:
			return fmt.Errorf("no newer version of a plugin %q is waiting: magpie %s shows the ones that are", args[1], k.cmd)
		case 1:
		default:
			return fmt.Errorf("more than one plugin is named %q: give its id (%s)", args[1], strings.Join(ids, ", "))
		}
		if err := davsync.TakePlugin(context.Background(), ids[0]); err != nil {
			return err
		}
		return syncShow(k)
	case "off":
		// the other's is turned off by its own command, not by a slip
		if c, ok := davsync.Load(); ok && c.Kind() != k.name {
			return fmt.Errorf("%s sync is on, not %s: magpie %s off turns it off", c.Kind(), k.name, strings.ToLower(c.Kind()))
		}
		if err := davsync.Off(); err != nil {
			return err
		}
		if k.cmd == "s3" {
			fmt.Println("S3 sync is off; the file in the bucket stays")
		} else if k.cmd == "github" {
			fmt.Println("GitHub sync is off; the encrypted file and its commit history stay")
		} else if k.cmd == "azure" {
			fmt.Println("Azure Blob sync is off; the file in the container stays")
		} else if k.cmd == "drive" {
			fmt.Println("Google Drive sync is off; the file in Google Drive stays")
		} else {
			fmt.Println("WebDAV sync is off; the file on the server stays")
		}
		return nil
	case "help", "-h", "--help":
		fmt.Print(k.usage)
		return nil
	}
	return fmt.Errorf("unknown %s command %q\n\n%s", k.cmd, args[0], k.usage)
}

// syncSet turns sync on (on), or changes it (set): what is not given
// stays as it was. On, with the other kind on, it moves there (to the
// server of its kind kept from before, when nothing else is given), keeping
// the passphrase and what is synced.
func syncSet(k syncKind, args []string, on bool) error {
	c, was := davsync.Load()
	if was && c.Kind() != k.name {
		if !on {
			return fmt.Errorf("%s sync is on, not %s: magpie %s set changes it; %s", c.Kind(), k.name, strings.ToLower(c.Kind()), k.turnOn())
		}
		next := davsync.Config{Passphrase: c.Passphrase, Keys: c.Keys, Agents: c.Agents, Library: c.Library, Memory: c.Memory, Usage: c.Usage, SessionTitles: c.SessionTitles, SignIns: c.SignIns, SignInsExcept: c.SignInsExcept, SignInsPark: c.SignInsPark, AgentFiles: c.AgentFiles, Pages: c.Pages, ProviderSettingsHere: c.ProviderSettingsHere,
			Providers: c.Providers, Settings: c.Settings, Profiles: c.Profiles}
		if o, ok := c.Kept(k.name); ok { // its server, as it was kept when sync moved from it
			next.URL, next.User, next.Endpoint, next.Region, next.PathStyle, next.UserAgent, next.Branch = o.URL, o.User, o.Endpoint, o.Region, o.PathStyle, o.UserAgent, o.Branch
			next.GitName, next.GitEmail = o.GitName, o.GitEmail
		}
		c = next
	}
	if !was {
		if !on {
			return fmt.Errorf("%s sync is off: %s", k.name, k.turnOn())
		}
		c = davsync.Config{Keys: true, Agents: true}
	}
	askPass, askPhrase := false, c.Passphrase == ""
	address := false
	secretName := "password"
	if k.cmd == "s3" || k.cmd == "azure" {
		secretName = "secret"
	} else if k.cmd == "github" {
		secretName = "token"
	} else if k.cmd == "drive" {
		secretName = "sign-in"
	}
	var bucket, prefix, endpoint, gfolder *string
	titles := false // asked for by name
	for _, a := range args {
		key, v, ok := strings.Cut(a, "=")
		if !ok || strings.Contains(key, "://") { // the address, bare, = in it or not
			if address {
				return fmt.Errorf("one address, not %q too\n\n%s", a, k.usage)
			}
			key, v, address = "address", a, true
		}
		switch {
		case key == "address":
			c.URL = v
		case key == "user" && k.cmd == "webdav", key == "access-key-id" && k.cmd == "s3":
			c.User = v
		case key == "user-agent" && (k.cmd == "s3" || k.cmd == "webdav"): // none: Go's own again
			c.UserAgent = v
		case key == "branch" && k.cmd == "github":
			c.Branch = v
		case key == "commit-as" && k.cmd == "github": // "name <email>", or default
			if c.GitName, c.GitEmail, ok = commitAs(v); !ok {
				return fmt.Errorf("commit-as=\"name <email>\" or commit-as=default, not %q", v)
			}
		case key == "bucket" && k.cmd == "s3":
			bucket = &v
		case key == "prefix" && (k.cmd == "s3" || k.cmd == "azure"):
			prefix = &v
		case key == "endpoint" && (k.cmd == "s3" || k.cmd == "azure"):
			endpoint = &v
		case key == "region" && k.cmd == "s3":
			c.Region = v
		case key == "folder" && k.cmd == "drive":
			gfolder = &v
		case key == secretName, key == "passphrase": // not in the shell's history, nor in ps
			if v != "" {
				return fmt.Errorf("the %s is asked for, not given: %s= alone", key, key)
			}
			if key == secretName {
				askPass = true
			} else {
				askPhrase = true
			}
		case key == "sign-ins-except": // ids, comma-separated; none: none left out
			c.SignInsExcept = nil
			for _, id := range strings.Split(v, ",") {
				if strings.EqualFold(strings.TrimSpace(v), "none") {
					break
				}
				if id = strings.TrimSpace(id); id != "" && !slices.Contains(c.SignInsExcept, id) {
					c.SignInsExcept = append(c.SignInsExcept, id)
				}
			}
		case key == "keys", key == "agents", key == "library", key == "usage", key == "session-titles", key == "sign-ins", key == "sign-ins-park", key == "path-style" && k.cmd == "s3",
			key == "providers", key == "settings", key == "profiles", key == "memory", key == "provider-settings-here", key == "agent-settings", key == "artifacts",
			key == "skills", key == "mcp":
			if v != "yes" && v != "no" {
				return fmt.Errorf("%s=yes|no, not %q", key, v)
			}
			yes := v == "yes"
			switch key {
			case "keys":
				c.Keys = yes
			case "agents":
				c.Agents = yes
			case "path-style":
				c.PathStyle = yes
			case "usage":
				c.Usage = yes
			case "session-titles":
				c.SessionTitles, titles = yes, yes
			case "sign-ins":
				c.SignIns = yes
			case "sign-ins-park":
				c.SignInsPark = yes
			case "agent-settings":
				c.AgentFiles = yes
			case "artifacts":
				c.Pages = yes
			case "provider-settings-here":
				c.ProviderSettingsHere = yes
			case "providers":
				c.Providers = &yes
			case "settings":
				c.Settings = &yes
			case "profiles":
				c.Profiles = &yes
			case "memory":
				c.Memory = &yes
			case "skills":
				c.Skills = &yes
			case "mcp":
				c.MCP = &yes
			default:
				c.Library = &yes
			}
		case k.cmd == "s3":
			return fmt.Errorf("unknown field %q (address, bucket, prefix, endpoint, region, access-key-id, secret, passphrase, path-style, user-agent, providers, settings, profiles, keys, agents, library, skills, mcp, memory, usage, session-titles, sign-ins, sign-ins-except, sign-ins-park, artifacts, agent-settings, provider-settings-here)", key)
		case k.cmd == "azure":
			return fmt.Errorf("unknown field %q (address, prefix, endpoint, secret, passphrase, providers, settings, profiles, keys, agents, library, skills, mcp, memory, usage, session-titles, sign-ins, sign-ins-except, sign-ins-park, artifacts, agent-settings, provider-settings-here)", key)
		case k.cmd == "drive":
			return fmt.Errorf("unknown field %q (folder, sign-in, passphrase, providers, settings, profiles, keys, agents, library, skills, mcp, memory, usage, session-titles, sign-ins, sign-ins-except, sign-ins-park, artifacts, agent-settings, provider-settings-here)", key)
		case k.cmd == "github":
			return fmt.Errorf("unknown field %q (address, branch, commit-as, token, passphrase, providers, settings, profiles, keys, agents, library, skills, mcp, memory, usage, session-titles, sign-ins, sign-ins-except, sign-ins-park, artifacts, agent-settings, provider-settings-here)", key)
		default:
			return fmt.Errorf("unknown field %q (address, user, password, passphrase, user-agent, providers, settings, profiles, keys, agents, library, skills, mcp, memory, usage, session-titles, sign-ins, sign-ins-except, sign-ins-park, artifacts, agent-settings, provider-settings-here)", key)
		}
	}
	if titles && !c.Usage {
		return errors.New("session-titles=yes goes with the usage: usage=yes session-titles=yes")
	}
	if k.cmd == "drive" { // the account signed in with, and the folder
		if c.URL == "" || c.GDrive() {
			f := c.GDriveFolder()
			if gfolder != nil {
				f = *gfolder
			}
			c.URL = davsync.GDriveAddress(davsync.GDriveAccount(c.URL), f)
		}
	} else if k.cmd == "azure" {
		if err := azureAddress(&c, prefix, endpoint); err != nil {
			return err
		}
	} else if endpoint != nil {
		c.Endpoint = *endpoint
	}
	if k.cmd != "azure" && (bucket != nil || prefix != nil) {
		b, p := s3Parts(c.URL)
		if bucket != nil {
			b = strings.TrimSpace(*bucket)
		}
		if prefix != nil {
			p = strings.Trim(strings.TrimSpace(*prefix), "/")
		}
		c.URL = "s3://" + b
		if p != "" {
			c.URL += "/" + p
		}
	}
	if strings.TrimSpace(c.URL) == "" || c.URL == "s3://" {
		return fmt.Errorf("no address\n\n%s", k.usage)
	}
	// a wrong one said before any secret is typed
	if c.Kind() != k.name {
		if k.cmd == "s3" {
			return fmt.Errorf("%q is not an S3 address (s3://bucket or s3://bucket/prefix)", c.URL)
		}
		if k.cmd == "github" {
			return fmt.Errorf("%q is not a GitHub address (github://owner/repo or github://owner/repo/folder)", c.URL)
		}
		if k.cmd == "azure" {
			return fmt.Errorf("%q is not an Azure Blob container's address (https://<account>.blob.core.windows.net/<container>)", c.URL)
		}
		if k.cmd == "drive" {
			return fmt.Errorf("%q is not a Google Drive address (gdrive://<email>[/<folder>]): magpie drive on folder=… signs in with Google", c.URL)
		}
		if c.GDrive() {
			return fmt.Errorf("%q is not a WebDAV address (https://...): magpie drive on signs in to Google Drive", c.URL)
		}
		if c.Azure() {
			return fmt.Errorf("%q is not a WebDAV address (https://...): magpie azure on %s for an Azure Blob container", c.URL, c.URL)
		}
		if c.GitHub() {
			return fmt.Errorf("%q is not a WebDAV address (https://...): magpie github on %s for a GitHub repository", c.URL, c.URL)
		}
		return fmt.Errorf("%q is not a WebDAV address (https://…): magpie s3 on %s for an S3 bucket", c.URL, c.URL)
	}
	// Google Drive's account is the sign-in's: none yet, it is made below
	if signedOut := k.cmd == "drive" && c.URL == davsync.GDriveAddress("", c.GDriveFolder()); signedOut {
		askPass = true
	} else if err := davsync.Check(c); err != nil {
		return err
	}
	if k.cmd == "s3" && strings.TrimSpace(c.User) == "" {
		return errors.New("no access key: access-key-id=…, the secret is asked for")
	}
	// the password saved goes only to the server and user it was given
	// for: Configure keeps it there, and says when one has to be typed
	c.Password = ""
	if kept, needed := davsync.SavedPassword(c); needed || (c.User != "" || k.cmd != "webdav") && !kept {
		askPass = true
	}
	var err error
	if askPass && k.cmd == "drive" {
		if c.GoogleSignIn, err = googleSignIn(); err != nil {
			return err
		}
	} else if askPass {
		prompt := "Password for " + host(c.URL) + ": "
		if k.cmd == "s3" {
			prompt = "Secret for the access key " + c.User + ": "
		} else if k.cmd == "github" {
			prompt = "GitHub token for " + c.URL + ": "
		} else if k.cmd == "azure" {
			prompt = "SAS token or account key for " + c.AzureContainerURL() + ": "
		}
		if c.Password, err = secret(secretName, prompt, false); err != nil {
			return err
		}
	}
	if askPhrase {
		if c.Passphrase, err = passphrase("Passphrase (the same on every computer): ", true); err != nil {
			return err
		}
	}
	if err := davsync.Configure(c); err != nil {
		return err
	}
	// and sync at once, so a wrong address or password shows now
	if err := syncNow(k); err != nil {
		fmt.Fprintln(os.Stderr, muted.Render(fmt.Sprintf("It is on: magpie %s set k=v… changes it, magpie %s off turns it off.", k.cmd, k.cmd)))
		return err
	}
	return nil
}

// googleSignIn signs in with Google in the browser for magpie drive: the
// sign-in's id, for Configure to take its account and token from. Ctrl-C
// ends it.
func googleSignIn() (string, error) {
	st, err := davsync.StartGDriveSignIn()
	if err != nil {
		return "", err
	}
	fmt.Fprintln(os.Stderr, "Sign in with Google in the browser; if it didn't open, open this link on this computer:")
	fmt.Fprintln(os.Stderr, "  "+st.URL)
	openURLInBrowser(st.URL)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	end, err := davsync.WaitGDriveSignIn(ctx, st.ID)
	if err != nil {
		davsync.CancelGDriveSignIn(st.ID)
		return "", errors.New("the Google sign-in was cancelled")
	}
	if end.Error != "" {
		davsync.CancelGDriveSignIn(st.ID)
		return "", errors.New(end.Error)
	}
	fmt.Fprintln(os.Stderr, muted.Render("Signed in to Google Drive as "+end.Email))
	return st.ID, nil
}

// commitAs is commit-as's "name <email>": the two parts, or none for
// default (davsync checks what they are).
func commitAs(v string) (name, email string, ok bool) {
	v = strings.TrimSpace(v)
	if strings.EqualFold(v, "default") {
		return "", "", true
	}
	name, rest, ok := strings.Cut(v, "<")
	email, tail, closed := strings.Cut(rest, ">")
	if !ok || !closed || strings.TrimSpace(tail) != "" {
		return "", "", false
	}
	name, email = strings.TrimSpace(name), strings.TrimSpace(email)
	return name, email, name != "" && email != ""
}

// azureAddress reads magpie azure's address into c: the container's
// https:// URL into azure://<account>/<container>[/<prefix>] and the
// endpoint, then prefix= and endpoint= over it. A SAS token in it is
// refused: it would stay in the shell's history.
func azureAddress(c *davsync.Config, prefix, endpoint *string) error {
	if u := strings.TrimSpace(c.URL); strings.HasPrefix(strings.ToLower(u), "http://") || strings.HasPrefix(strings.ToLower(u), "https://") {
		address, ep, sas, err := davsync.ParseAzureContainer(u)
		if err != nil {
			return err
		}
		if sas != "" || strings.Contains(u, "sig=") {
			return errors.New("the SAS token is asked for, not given: the container's address alone, without ?…, and paste the token (or the whole SAS URL) when asked")
		}
		c.URL, c.Endpoint = address, ep
	}
	if endpoint != nil {
		c.Endpoint = strings.TrimSpace(*endpoint)
	}
	if prefix != nil && c.Azure() {
		rest := strings.TrimSpace(c.URL)[len("azure://"):]
		account, rest, _ := strings.Cut(rest, "/")
		container, _, _ := strings.Cut(rest, "/")
		c.URL = "azure://" + account + "/" + container
		if p := strings.Trim(strings.TrimSpace(*prefix), "/"); p != "" {
			c.URL += "/" + p
		}
	}
	return nil
}

// s3Parts are an s3:// address's bucket and prefix.
func s3Parts(address string) (bucket, prefix string) {
	rest, _ := strings.CutPrefix(strings.TrimSpace(address), "s3://")
	bucket, prefix, _ = strings.Cut(rest, "/")
	return bucket, strings.Trim(prefix, "/")
}

func host(address string) string {
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		return u.Host
	}
	return address
}

// syncNow syncs once, then says how it went.
func syncNow(k syncKind) error {
	if _, ok := davsync.Load(); !ok {
		return fmt.Errorf("%s sync is off: %s", k.name, k.turnOn())
	}
	// no time limit: davsync ends a request that stops moving (#657)
	if err := davsync.SyncNow(context.Background()); err != nil {
		return fmt.Errorf("couldn't sync: %w", err)
	}
	return syncShow(k)
}

// syncShow is sync as Settings shows it, whichever kind is on: never the
// secrets.
func syncShow(k syncKind) error {
	v := davsync.Status()
	if !v.On {
		fmt.Println(k.name + " sync is off")
		if k.cmd == "drive" {
			fmt.Println(muted.Render("magpie drive on keeps providers, settings, profiles, agents' models and the library the same on every computer through Google Drive (magpie drive help)"))
		} else if k.cmd == "azure" {
			fmt.Println(muted.Render("magpie azure on https://<account>.blob.core.windows.net/<container> keeps providers, settings, profiles, agents' models and the library the same on every computer (magpie azure help)"))
		} else if k.cmd == "s3" {
			fmt.Println(muted.Render("magpie s3 on s3://<bucket> keeps providers, settings, profiles, agents' models and the library the same on every computer (magpie s3 help)"))
		} else if k.cmd == "github" {
			fmt.Println(muted.Render("magpie github on github://<owner>/<repo>[/<folder>] keeps providers, settings, profiles, agents' models and the library in an encrypted GitHub file (magpie github help)"))
		} else {
			fmt.Println(muted.Render("magpie webdav on <address> keeps providers, settings, profiles, agents' models and the library the same on every computer (magpie webdav help)"))
		}
		return nil
	}
	cmd := v.Kind
	var who []string
	if v.Kind == "s3" {
		at := "AWS"
		if e := v.Endpoint; e != "" {
			if !strings.Contains(e, "://") {
				e = "https://" + e
			}
			at = host(e)
		}
		who = append(who, at)
		if v.Region != "" {
			who = append(who, v.Region)
		}
		if v.PathStyle {
			who = append(who, "path-style")
		}
		if v.UserAgent != "" {
			who = append(who, "User-Agent "+v.UserAgent)
		}
		if v.User != "" {
			who = append(who, "access key "+v.User)
		}
		if v.PasswordSet {
			who = append(who, "secret saved")
		}
		fmt.Println(bold.Render("S3 sync"), v.URL, muted.Render(strings.Join(who, " · ")))
	} else if v.Kind == "github" {
		if v.Branch != "" {
			who = append(who, v.Branch)
		}
		if v.GitName != "" {
			who = append(who, "commits as "+v.GitName+" <"+v.GitEmail+">")
		}
		if v.PasswordSet {
			who = append(who, "token saved")
		}
		fmt.Println(bold.Render("GitHub sync"), v.URL, muted.Render(strings.Join(who, " · ")))
	} else if v.Kind == "azure" {
		if v.PasswordSet && v.AccountKey {
			who = append(who, "account key saved")
		} else if v.PasswordSet {
			who = append(who, "SAS token saved")
		}
		fmt.Println(bold.Render("Azure Blob sync"), v.Container, muted.Render(strings.Join(who, " · ")))
	} else if v.Kind == "drive" {
		where := "My Drive/magpie"
		if f := (davsync.Config{URL: v.URL}).GDriveFolder(); f != "" {
			where = "My Drive/" + f + "/magpie"
		}
		who = append(who, "signed in as "+davsync.GDriveAccount(v.URL))
		fmt.Println(bold.Render("Google Drive sync"), where, muted.Render(strings.Join(who, " · ")))
	} else {
		if v.User != "" {
			who = append(who, v.User)
		}
		if v.UserAgent != "" {
			who = append(who, "User-Agent "+v.UserAgent)
		}
		if v.PasswordSet {
			who = append(who, "password saved")
		}
		fmt.Println(bold.Render("WebDAV sync"), v.URL, muted.Render(strings.Join(who, " · ")))
	}

	var what []string
	if v.Providers && v.Keys {
		what = append(what, "providers with their API keys")
	} else if v.Providers {
		what = append(what, "providers without their API keys")
	}
	if v.Settings {
		what = append(what, "settings")
	}
	if v.Profiles {
		what = append(what, "profiles")
	}
	if v.Agents {
		what = append(what, "agents' models")
	}
	if v.Library {
		switch {
		case !v.Skills && !v.MCP:
			what = append(what, "library without its skills and MCP servers")
		case !v.Skills:
			what = append(what, "library without its skills")
		case !v.MCP:
			what = append(what, "library without its MCP servers")
		default:
			what = append(what, "library")
		}
	}
	if v.Memory {
		what = append(what, "memory")
	}
	if v.Usage {
		what = append(what, "usage")
		if v.SessionTitles {
			what[len(what)-1] += " with session titles"
		}
	}
	if v.SignIns {
		what = append(what, "sign-ins")
		if len(v.SignInsExcept) > 0 {
			what[len(what)-1] += " (not " + strings.Join(v.SignInsExcept, ", ") + ")"
		}
		if v.SignInsPark {
			what[len(what)-1] += ", and the ones that can't be copied kept on the server for this computer"
		}
	}
	if v.AgentFiles {
		what = append(what, "agent settings")
	}
	if v.Pages {
		what = append(what, "Artifacts")
	}
	fmt.Println("  syncs", strings.Join(what, ", "))
	if v.Providers && v.ProviderSettingsHere {
		fmt.Println(muted.Render("  only the providers' list and keys sync; their settings stay on this computer (provider-settings-here=no syncs them)"))
	}
	if left := leftOut(v); len(left) > 0 {
		fmt.Println(muted.Render("  stays as it is on each computer: " + strings.Join(left, ", ")))
	}
	if o := v.Other; o != nil {
		if o.Kind == "s3" {
			fmt.Println(muted.Render("  S3 " + o.URL + " is kept, not synced to: magpie s3 on moves back to it"))
		} else if o.Kind == "github" {
			fmt.Println(muted.Render("  GitHub " + o.URL + " is kept, not synced to: magpie github on moves back to it"))
		} else if o.Kind == "azure" {
			fmt.Println(muted.Render("  Azure Blob " + o.Container + " is kept, not synced to: magpie azure on moves back to it"))
		} else if o.Kind == "drive" {
			fmt.Println(muted.Render("  Google Drive " + o.URL + " is kept, not synced to: magpie drive on moves back to it"))
		} else {
			fmt.Println(muted.Render("  WebDAV " + o.URL + " is kept, not synced to: magpie webdav on moves back to it"))
		}
	}

	switch {
	case v.Error != "":
		fmt.Println("  couldn't sync:", v.Error+userAgentHow(v.Error))
	case v.Last.IsZero():
		fmt.Println("  " + muted.Render("not synced yet"))
	default:
		fmt.Println(" ", green.Render("✓"), "synced", syncWhen(v.Last))
	}
	if v.UsageError != "" {
		fmt.Println("  couldn't share usage:", v.UsageError+userAgentHow(v.UsageError))
	}
	libraryLines(v)
	if v.Plugins != nil {
		pluginLines(*v.Plugins, k)
	}
	if v.PagesSaid != nil {
		pagesLines(*v.PagesSaid)
	}
	if len(v.SignIn) > 0 {
		fmt.Println("  synced settings use these, not signed in on this computer (sync carries settings, not sign-ins, unless sign-ins=yes; to use one here: magpie accounts add <id>; to remove its settings on every computer: magpie "+k.cmd+" forget <id>):", strings.Join(v.SignIn, ", "))
	}
	if len(v.SignInsStay) > 0 {
		fmt.Println("  sign-ins stay on the computer they came from and aren't signed in here:", strings.Join(v.SignInsStay, ", "))
	}
	for _, p := range v.Parked {
		fmt.Printf("  sign-ins kept on the server for %s, changed %s: %s (magpie %s take %s)\n", p.Name, p.At.Local().Format("2006-01-02 15:04"), strings.Join(p.Subs, ", "), k.cmd, p.Computer)
	}
	if n := v.Notice; n != nil && n.Restored {
		fmt.Println("  Restored from the server:", partNames(n.Here))
		fmt.Println(muted.Render("  This computer's setup from before is kept in " + tilde(n.Saved) + " (magpie " + cmd + " undo puts it back; magpie " + cmd + " dismiss clears this)"))
	} else if n != nil {
		if len(n.Here) > 0 && n.Followed {
			fmt.Println("  This computer follows the server, so what was changed here is replaced by the server's:", partNames(n.Here))
		} else if len(n.Here) > 0 {
			fmt.Println("  Replaced here by newer ones from another computer:", partNames(n.Here))
		}
		if len(n.There) > 0 {
			fmt.Println("  Replaced on the server by this computer's newer ones:", partNames(n.There))
		}
		dir := n.Saved
		if dir == "" {
			dir = filepath.Join(settings.Dir(), "sync")
		}
		fmt.Println(muted.Render("  The copies replaced are kept in " + tilde(dir) + " (magpie restore opens one; magpie " + cmd + " dismiss clears this)"))
	}
	if a := v.Applied; a != nil {
		fmt.Println(muted.Render("  The last sync brought in " + partNames(a.Parts) + " " + syncWhen(a.At) + " (magpie " + cmd + " undo-sync puts back what was here)"))
	}
	if v.FollowServer {
		fmt.Println("  follows the server: takes its setup, sends none of its own (magpie " + cmd + " follow off syncs both ways)")
	}
	if v.Usage {
		kept := fmt.Sprintf("the last %d days", v.UsageDays)
		if v.UsageDays == davsync.AllUsageDays {
			kept = "every day"
		}
		fmt.Println(muted.Render("  The server keeps " + kept + " of this computer's usage (magpie " + cmd + " usage-days 90|365|all changes it)"))
	}
	if v.Pages && v.PageMB != davsync.PageMBChoices[0] {
		fmt.Println(muted.Render(fmt.Sprintf("  Versions of Artifacts pages of up to %d MB sync (magpie %s page-size 32|128|512|1024 changes it)", v.PageMB, cmd)))
	}
	every := fmtSyncAutoEvery(v.Auto)
	switch {
	case v.Auto == 0:
		fmt.Println(muted.Render("  Syncs only when asked: magpie " + cmd + " now syncs once (magpie " + cmd + " auto 3 syncs by itself again)"))
	case !gateway.Running():
		fmt.Println(muted.Render(fmt.Sprintf("  No gateway runs here: nothing syncs by itself until one does (the app, magpie web or magpie serve), every %s; magpie %s now syncs once", every, cmd)))
	default:
		fmt.Println(muted.Render(fmt.Sprintf("  Syncs by itself every %s (magpie %s auto changes it)", every, cmd)))
	}
	return nil
}

func parseSyncAutoArg(raw string) (int, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "off" {
		return davsync.Manual, true
	}
	if h, ok := strings.CutSuffix(s, "h"); ok {
		n, err := strconv.Atoi(h)
		return n * 60, err == nil && n > 0
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

func parseUsageDaysArg(raw string) (int, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "all" {
		return davsync.AllUsageDays, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n > 0 && slices.Contains(davsync.UsageDaysChoices, n)
}

func fmtSyncAutoEvery(minutes int) string {
	switch {
	case minutes == 60:
		return "1 hour"
	case minutes > 60 && minutes%60 == 0:
		return fmt.Sprintf("%d hours", minutes/60)
	default:
		return fmt.Sprintf("%d minutes", minutes)
	}
}

func syncWhen(t time.Time) string {
	if y, m, d := time.Now().Date(); t.Year() == y && t.Month() == m && t.Day() == d {
		return t.Format("at 15:04")
	}
	return t.Format("2006-01-02 15:04")
}

// leftOut is the parts v doesn't sync, as Settings names them.
func leftOut(v davsync.View) []string {
	var out []string
	for _, p := range []struct {
		on   bool
		name string
	}{{v.Providers, "providers"}, {v.Settings, "settings"}, {v.Profiles, "profiles"}, {v.Agents, "agents' models"}, {v.Library, "library"}, {v.Memory, "memory"}} {
		if !p.on {
			out = append(out, p.name)
		}
	}
	return out
}

// libraryLines says what of the library didn't go or come: the skills and
// plugins with files too big to sync, and the skills that couldn't be
// fetched or given to an agent here, as Settings does. Without it a server
// with no window read "synced" over a skill that stayed behind
// (TheMist016 on X).
func libraryLines(v davsync.View) {
	if len(v.LibraryLeft) > 0 {
		fmt.Println("  files too big to sync stay on this computer only, in:", strings.Join(backup.ShownNames(v.LibraryLeft), ", "))
	}
	for _, p := range v.LibraryProblems {
		fmt.Println("  skill", backup.ShownNames([]string{p})[0])
	}
}

// pagesLines says what of the Artifacts pages isn't on the other computers,
// or not here, and why.
func pagesLines(p davsync.Pages) {
	if p.Error != "" {
		fmt.Println("  couldn't sync Artifacts:", p.Error+userAgentHow(p.Error))
	}
	for _, f := range p.Failed {
		if f.Title == "" { // it was never read
			fmt.Println("  couldn't sync Artifacts:", f.Why)
			continue
		}
		fmt.Println("  couldn't sync the page " + backup.ShownNames([]string{f.Title})[0] + ": " + f.Why)
	}
	if len(p.TooBig) > 0 {
		fmt.Println("  pages whose newest version is too big to sync:", strings.Join(backup.ShownNames(p.TooBig), ", "))
	}
	if p.Left > 0 {
		fmt.Println(muted.Render(fmt.Sprintf("  pages still to sync: %d (the next syncs go on)", p.Left)))
	}
}

// printPlan says what a sync would do now.
func printPlan(p davsync.Plan, k syncKind) {
	if p.Empty {
		fmt.Println("The server has no file yet: this computer's setup goes up.")
		return
	}
	do := map[string]string{"in": "comes in from the server", "up": "goes up to the server", "same": "the same on both", "off": "not synced: stays as it is here"}
	changes := 0
	for _, pp := range p.Parts {
		line := "  " + partNames([]string{pp.Part}) + ": " + do[pp.Do]
		if pp.Replaces {
			line += ", replacing a change made here (a copy is kept)"
		}
		fmt.Println(line)
		if pp.Do == "in" || pp.Do == "up" {
			changes++
		}
		for _, it := range pp.Items {
			fmt.Println(muted.Render("      " + it.Change + " " + it.Kind + " " + it.Name))
		}
	}
	if m := p.Memory; m != nil {
		fmt.Printf("  memory: %d in, %d up\n", m.In, m.Up)
		changes++
	}
	if p.SignIns > 0 {
		fmt.Printf("  sign-ins: %d change here\n", p.SignIns)
		changes++
	}
	if len(p.SignInsStay) > 0 {
		fmt.Println("  sign-ins stay on the computer they came from and aren't signed in here:", strings.Join(p.SignInsStay, ", "))
	}
	if len(p.PluginsGone) > 0 {
		fmt.Println("  plugins removed here, as another computer removed them:", strings.Join(p.PluginsGone, ", "))
	}
	if changes == 0 {
		fmt.Println(muted.Render("  nothing would change"))
	} else {
		fmt.Println(muted.Render("  magpie " + k.cmd + " now syncs; magpie " + k.cmd + " undo-sync puts back what it brought in"))
	}
}

// partNames are davsync's parts, as Settings names them.
func partNames(ps []string) string {
	names := map[string]string{"agents": "agents' models", "agentfiles": "agents' settings"}
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p
		if n, ok := names[p]; ok {
			out[i] = n
		}
	}
	return strings.Join(out, ", ")
}

// pluginLines says of the plugins added from a folder what Sync couldn't
// take, and which changed copy has a newer version waiting.
func pluginLines(p davsync.LocalPlugins, k syncKind) {
	shown := func(names ...string) string { return strings.Join(backup.ShownNames(names), ", ") }
	if p.Error != "" {
		fmt.Println("  couldn't sync plugins:", p.Error+userAgentHow(p.Error))
	}
	for _, f := range p.Failed {
		what := "plugin " + shown(f.Name)
		if f.Name == "" { // its file was never read
			what = "a plugin"
		}
		fmt.Println("  couldn't sync " + what + ": " + f.Why)
	}
	if len(p.TooBig) > 0 {
		fmt.Println("  plugins too big to sync, on this computer only:", shown(p.TooBig...))
	}
	for _, f := range p.Stays {
		fmt.Println(muted.Render("  files of plugin " + shown(f.Name) + " that stay on this computer: " + shown(f.Files...)))
	}
	if len(p.Off) > 0 {
		fmt.Println(muted.Render("  plugins switched off here, as this computer has another of the same name: " + shown(p.Off...)))
	}
	for _, e := range p.Edited {
		fmt.Printf("  plugin %s was changed on this computer, so it wasn't updated: magpie %s update-plugin %s takes the newer version and keeps the changed files in %s\n", shown(e.Name), k.cmd, e.ID, tilde(plugin.LocalsKept()))
	}
}
