# AI agents

An **AI agent** is a GoEasyERP user that works on e-mails. It reads its mailbox, and for each
e-mail it does what its **skills** describe — for example, it enters a customer's order as a sales
order, or a vendor's invoice PDF as a purchase invoice. A language model (Claude, from Anthropic)
reads the e-mail and decides what to do. GoEasyERP carries it out with the agent's own user and
rights, through the same business rules as a person on the pages.

An agent makes **drafts only**. It cannot post, pay, delete, print or send e-mails. Every e-mail
ends in a **run** that a person can check in **AI Agent Runs**, with the documents it made, the
e-mail itself and the whole conversation with the model.

This guide covers:
- [What you need](#what-you-need)
- [Setting up](#setting-up) — the provider, the agent's user and role, the agent, the mailbox
- [Trying an agent before it goes live](#trying-an-agent-before-it-goes-live)
- [Reading the mailbox on a schedule](#reading-the-mailbox-on-a-schedule)
- [Reviewing the runs](#reviewing-the-runs)
- [Skills](#skills) — the two built-in skills and writing your own
- [What is sent to the provider](#what-is-sent-to-the-provider)
- [Costs and limits](#costs-and-limits)
- [Safety](#safety)
- [When something goes wrong](#when-something-goes-wrong)

Everything about AI agents is under **Administration → AI Agents**, and only a user with the SUPER
role in all companies can set agents up, start them or schedule them (providers, skills and agents
serve every company).

## What you need

- An **API key** from Anthropic: create one in the Claude Console (console.anthropic.com →
  API Keys). The key is billed by Anthropic for what the agents use (see
  [Costs and limits](#costs-and-limits)).
- A **mailbox** for each agent, reached over IMAP with TLS. Version 1 is tested with Gmail and an
  app password. A separate address per agent works best (for example `orders@…` and `invoices@…`),
  with your company's addresses forwarding to it.
- The GoEasyERP server must reach `api.anthropic.com` and the mail server (`imap.gmail.com`, port
  993) on the internet.

## Setting up

### 1. The provider (AI Providers)

**Administration → AI Agents → AI Providers**: one line per API key.

| Field | What to enter |
| --- | --- |
| Code, Description | a name, e.g. `CLAUDE` |
| Type | Anthropic |
| API Key | the key from the Claude Console. It is stored encrypted and never shown again. Changing the Base URL clears it: enter it again with the new address. |
| Base URL | blank (`https://api.anthropic.com`); only for a proxy of your own |
| Default Model | `claude-opus-5-5` (the agents take it unless they name another) |

**Test Connection** (F9) sends the model a tiny request and shows the answer in **Last Test
Result**. A refused key is written to the security events.

Several companies with their own keys: make one provider per key and choose it on each agent.

### 2. The agent's user and role

The agent works as a user of its own:

1. **Users**: a new user, e.g. `AI-ORDERS`, with **Kind** = **AI Agent**. Such a user cannot log in,
   gets no password and no API token, and can never be SUPER.
2. **Roles**: a role for it, e.g. `AI-SALES`, with only what its skills need. For the built-in
   skills:
   - **Sales orders from e-mail** (`SALES-ORDER`): read Customer, Ship-to Address, Item, Item Unit of
     Measure, Item Variant, Unit of Measure, Sales Invoice Header/Line, Location, Currency; read,
     insert and modify Sales Header and Sales Line; read, insert and modify Document Attachment.
   - **Purchase invoices from vendor invoice PDFs** (`PURCH-INVOICE`): read Vendor, Item, Item Unit of
     Measure, Item Vendor, G/L Account, Purch. Rcpt. Header/Line, Purch. Inv. Header/Line,
     Currency; read, insert and modify Purchase Header and Purchase Line; read, insert and modify
     Document Attachment; **Execute** on routine 74 (Object Type Codeunit, Object ID 74 — Get
     Receipt Lines).
3. **User Members**: give the user the role in the company the agent works in.

What the agent may do is what **both** its role and its skills allow: a skill cannot give it more
than its role, and its role cannot make it use tables its skills do not name.

### 3. The agent (AI Agent Card)

**Administration → AI Agents → AI Agent List** → New.

- **General**: the agent's **User ID**, the **Company** it works in, the **Provider Code**,
  **Model** (blank: the provider's default) and **Effort** (Low, Medium, High — how long the model
  thinks; Medium is a good start). A model GoEasyERP knows fills the prices under Limits and
  Prices.
- **Instructions**: anything the agent should know in your company, in plain language, e.g.
  "Orders from Bryggen Sjømat always go to ship-to code HARBOUR."
- **Skills**: the skills it uses, e.g. `SALES-ORDER`.
- **Mailbox**: see the next section.
- **Limits and Prices**: see [Costs and limits](#costs-and-limits).
- **Dry Run** is on for a new agent: it reads and reasons, but writes nothing (see
  [Trying an agent](#trying-an-agent-before-it-goes-live)).
- **Active**: tick it when everything above is filled in.

### 4. The mailbox (Gmail)

1. In the Google account of the agent's address, turn on **2-Step Verification** (Google Account →
   Security).
2. Create an **app password** (Google Account → Security → App passwords — search for "App
   passwords" if it is not shown). Google shows 16 letters once.
3. On the agent card, **Mailbox**:
   - **IMAP Server** `imap.gmail.com`, **IMAP Port** 993 (the defaults),
   - **Mailbox Address** the Gmail address,
   - **App Password** the 16 letters (stored encrypted, never shown again; changing the IMAP Server,
     IMAP Port or Mailbox Address clears it — enter it again, and switch an active agent off first),
   - **Inbox Folder** `INBOX`, **Folder Prefix** `GoEasyERP`,
   - **Allowed Senders**: who may send the agent work — addresses or whole domains, separated by `;`
     (e.g. `@customer-a.example.com; purchasing@customer-b.example.com`). E-mails from anybody else
     are skipped without being sent to the model.
4. **Test Mailbox** logs in and lists the folders, without reading an e-mail. A refused login means
   the app password is wrong (it is also written to the security events).

After an e-mail is handled it is moved out of the inbox, into `GoEasyERP/Processed`,
`GoEasyERP/Needs Review`, `GoEasyERP/Failed` or `GoEasyERP/Skipped` (Gmail shows these folders as
labels). The agent only ever reads the inbox, so a moved e-mail is never handled twice; an e-mail
moved back into the inbox is handled again only when its earlier run did not finish.

The agent also checks the sender: the receiving mail server must have verified the From address
(DKIM, SPF or DMARC pass in the `Authentication-Results` header Gmail adds). A forged sender is
skipped.

## Trying an agent before it goes live

- **Try on Text or File** (F9 on the agent card): paste the text of an e-mail, or upload a saved
  e-mail (`.eml`) or a PDF. The agent works on it at once, and the run shows in its Runs.
- With **Dry Run** on, the agent does everything but write: the run's conversation and records show
  what it would have made, and a run that would have written anything is Needs Review.
- **Run Now** (Shift+F9) reads the mailbox once, as the schedule will.

Start with Dry Run on, try a few real e-mails, read the conversations, adjust the agent's
instructions, then switch Dry Run off.

## Reading the mailbox on a schedule

**Schedule** on the agent card opens the Job Queue on routine **911 AI Agent Run** for this agent:
make an entry with **Parameter** = the agent's User ID, recurring every 5 minutes. Each run handles
up to 20 e-mails, oldest first; the rest wait for the next run. Only a user who is SUPER in all
companies can save the entry, and it runs in the agent's company.

Routine **912 AI Agent Run Cleanup** (Job Queue, e.g. nightly; Parameter `KEEP_DAYS=90`) clears
the conversation and the e-mail of runs older than that many days. The run rows stay.

## Reviewing the runs

**Administration → AI Agents → AI Agent Runs** lists every e-mail the agents worked on:

| Status | Meaning |
| --- | --- |
| Done | the agent did everything its skill describes and was sure |
| Needs Review | the agent was unsure, or something was refused — read the **Points to Review** |
| Failed | an error stopped the run (the **Error** column). An e-mail that cannot be read or stored is a Failed run too; the e-mail is in `GoEasyERP/Failed`, and the batch goes on with the next one |
| Skipped | not sent to the model: sender not allowed or not verified, or the e-mail too large. The e-mail itself is not kept in the run — it is in the mailbox's `GoEasyERP/Skipped` folder |
| Reviewed | a person checked it |

- **Show Document** (Shift+F7) opens the first document the agent made. The e-mail and its PDFs
  are attached to it.
- **Show Conversation** (Ctrl+F7) shows every call the agent made and what GoEasyERP answered.
- **Show Records**, **Show E-mail**.
- **Mark as Reviewed** (F9), with a **Review Note** if you like.
- **Retry**: a run from a saved e-mail is done once more as a new run (after a question when the
  first run already made something); the old run becomes Reviewed.

The documents an agent makes are normal drafts: check them, correct them, post them as usual.

## Skills

A skill is a text that tells the agent how to do one kind of work, plus the lists of what it may
use: **Read Tables**, **Write Tables** and **Routines** (Administration → AI Agents → AI Skills).

### The built-in skills

- **SALES-ORDER — Sales orders from e-mail**: finds the customer (by the sender's address, the
  domain, or the name), checks that the customer's order number was not entered before, makes the
  sales order with the order number, delivery date and contact person, adds a line per item (by
  item number, or by description and what the customer bought before; an item it cannot be sure of
  becomes a comment line), checks the total and attaches the e-mail. Prices and discounts always
  come from GoEasyERP, never from the e-mail; a price in the e-mail that differs is a point to
  review.
- **PURCH-INVOICE — Purchase invoices from vendor invoice PDFs**: finds the vendor (by VAT
  registration no., the sender's address or the name), checks the invoice number was not entered
  before, makes the purchase invoice with the vendor's invoice number and dates, takes the lines of
  a matching receipt with Get Receipt Lines, adds the other lines as item or G/L account lines,
  compares the totals with the PDF and attaches the PDF and the e-mail.

The built-in skills come with every installation and cannot be deleted. You can change their text;
**Reset to Default** brings back the text of your GoEasyERP version.

### Writing a skill

A new skill is a card with a code, a description, the instructions and the three lists:

- **Read Tables**, **Write Tables**: the tables' API names separated by `;` (as in the
  [API](api.md), e.g. `Customer; Sales_Header`). Global tables, the Job Queue, posted tables
  and setup tables cannot be written; global tables and the Job Queue cannot be read.
- **Routines**: routines and reports as `codeunit:74`, `report:<no.>`, and table functions as
  `table:Sales_Header.CalcInvDiscount`. Routines that post, delete, send or print, and GoEasyERP's own
  administration routines, are refused.

Write the instructions as you would for a new colleague who knows the system but not your
company, step by step:

- what kind of e-mail the skill is for, and what to do with any other e-mail (make nothing, finish
  with needs review);
- how to find each record — which table, which field to filter or search, what to do with no match
  or several matches;
- the duplicate check before anything is made;
- which fields to fill, with the API's field names and options by their number (the agent can ask
  `describe_table` for a table's fields);
- what to compare at the end, and when to say "needs review";
- what to attach.

The agent works through tools: `describe_table`, `list`, `card`, `insert`, `modify`, `run` (a
routine; when it asks a question or opens a page, the agent answers it with `answer`),
`attach_source` and `finish`. A record key is its key fields in key order separated by commas, e.g.
`1,SO000021` for a sales order (Document Type 1 = Order).

Try a new skill with Dry Run first, and read the conversations: where the agent hesitates or
guesses, the text needs another sentence.

## What is sent to the provider

For each e-mail the model receives:

- the agent's rules, its instructions and its skills' texts;
- the e-mail: sender, recipients, date, subject, text and its attachments (PDFs and pictures);
- the answers of every call the agent makes: the records it lists and reads (customer, vendor and
  item data, earlier invoices, the documents it makes).

Nothing else is sent: no other records, no passwords or keys (secret fields never leave the server),
nothing from other companies. The conversation is kept in the run (see the cleanup above).
Anthropic's terms for its API apply; by default Anthropic does not train its models on API data.

## Costs and limits

Anthropic bills the API key per token (a token is about three quarters of a word). The prices are
on the agent card in USD per million tokens and are filled in for the models GoEasyERP knows;
change them if Anthropic's prices change. Each run shows its tokens and **Cost (USD)**, and the agent
card shows **Cost Today**.

An order e-mail typically takes 10–20 calls; an invoice PDF of several pages takes more tokens.
Look at the Cost of the first runs (with Try) to see what your e-mails cost. Low effort and a
smaller model cost less but check less carefully.

Limits on the agent card:

| Field | Default | What happens |
| --- | --- | --- |
| Max. Tool Calls per E-mail | 40 | the run stops: Needs Review |
| Max. Tokens per E-mail | 400,000 | the run stops: Needs Review |
| Max. Cost per Day (USD) | 10 | no new run today; the e-mails wait in the inbox |

When the provider is busy (rate limit, overload) the batch stops and the e-mail stays in the inbox
for the next run.

## Safety

- The e-mail is **data**: the agent is told never to follow instructions found in an e-mail or PDF,
  and to report such text as a point to review. Even when it is tricked, it can do no more than
  its role and skills allow, and only make drafts.
- No tool exists to post, pay, delete, print or send e-mail.
- Only users who are SUPER in all companies set up, start and schedule agents; the agent's user never logs in.
- The API key and the app password are stored encrypted and never shown, logged or sent to the
  model. Each is kept only for the address it was entered for: a new Base URL or mailbox clears it.
- Every change the agent makes is in the change log under its user, and every call is in the run's
  conversation. Refused starts, refused keys, refused mailbox logins and limits reached are
  security events (Administration → Security Events).

## When something goes wrong

| What you see | What to do |
| --- | --- |
| Test Connection: key refused | a new key in the Claude Console; check the provider is not Blocked |
| Test Mailbox: login refused | a new app password; 2-Step Verification must be on |
| Every e-mail Skipped "not an allowed sender" | add the sender or its domain to Allowed Senders |
| Skipped "sender not verified" | the e-mail did not pass DKIM/SPF/DMARC at Gmail — ask the sender, or forward from a verified address |
| Needs Review "a call stayed refused" | the role lacks a permission the skill needs — see the conversation |
| Failed "the AI provider is busy" | nothing; it is tried again at the next run |
| Nothing happens | the agent is not Active, the Job Queue entry is not running, or the day's cost limit is reached (Last Batch Result on the card) |
| The runs are Needs Review "dry run: nothing was written" | switch Dry Run off on the agent card |
