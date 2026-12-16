---
name: deai-editing
description: Edit existing prose to remove formulaic, AI-sounding phrasing while preserving its facts, intent, tone, and required structure. Use for requests to humanize or de-AI manuals, articles, product copy, and other drafts; not for writing new content from scratch.
---

# Natural prose editing

Edit the text the user provides or identifies. Keep its meaning, factual claims, position, level of formality, audience, and necessary qualifications. Do not add unsupported examples, stronger promises, new conclusions, or a different point of view. If a claim seems wrong, flag it separately only when the user permits commentary; do not silently change the fact while doing a style edit.

Read the full draft before revising individual sentences. For a file, read the current version from disk, in sections if needed. Use the draft and the reference material the user supplied to support edits.

## Check what the text says

- Keep concrete facts and cut filler that merely praises a feature, declares its importance, or repeats a result as a broader benefit. A closing phrase such as “显著提升协作效率” needs particular scrutiny when the preceding sentence only describes a feature. Preserve substantive claims and the author's intended emphasis. Apply the rule above when a claim seems wrong.
- State the actual relationship when the supplied text or reference establishes it. For example, replace “导出功能与权限管理相关” with “只有管理员可以导出” if the manual explicitly says so. Keep “可能” when the relationship is uncertain and leave the relationship as stated when the material does not explain it.
- Keep each claim with the person or source that made it. A single interview supports “one interviewee reported slower exports,” while a broader claim about what users experienced requires broader evidence. Preserve the scope and wording of quotations, the level of certainty, and the citations attached to each claim. If an attribution or citation appears wrong or incomplete, flag the issue separately when the requested output allows commentary.

## Revise how it reads

Remove empty openings, generic transitions, repeated conclusions, symmetrical phrasing, forced three-part lists, and chat replies or offers of further help accidentally left in the text. Use a direct verb or a simple “is” or “are” when it expresses the same meaning. For example, “The report serves as a record of failed imports” can become “The report records failed imports.” Shorten sentences when that makes their meaning clearer. Keep a longer sentence when it reads naturally and preserves an important condition. Let sentence and paragraph lengths vary.

Read across paragraphs. Cut an opening sentence that only repeats its heading or a closing line that only restates the paragraph. Keep lines that add a result, a risk, or a next step. In a reply with visible shared context, lead with the decision or next step and trim background the reader already has. Keep the context a standalone document needs.

Review stock phrases such as "firstly/secondly/finally," "in conclusion," "it is worth noting," and their equivalents in the text's language. In Chinese, watch for "首先/其次/最后", "值得注意的是", "综上所述", "不仅……而且", "既……又", "赋能", "抓手", "闭环", "维度", and "底层逻辑". Treat words, punctuation, and sentence patterns as prompts to reread the passage in context. Keep wording that conveys a precise meaning or helps readers follow a sequence. Preserve the author's register and level of polish.

Keep formal documents formal and conversational writing conversational. When the user supplies a writing sample, use its word choice, rhythm, and punctuation to guide the edit. Preserve intentional colloquial language and emphasis, along with meaningful uncertainty. Leave clear, natural passages as written. Keep lists, headings, warnings, links, captions, and screenshot references when readers need them to complete a task; do not flatten a useful manual into prose merely to avoid a list.

For help content, preserve the order of user tasks, exact visible control names, prerequisites, expected results, and warnings. Do not invent interface details. If a screenshot or interface detail is missing, keep the existing placeholder or mark it as pending rather than guessing. When parallel language versions exist and the request covers the whole document set, edit each version for natural expression in that language; do not force sentence-by-sentence symmetry.

## Check the revision

Compare the revision with the source for dropped facts, changed conditions, invented details, altered attribution, and stronger claims. Read it once for flow and remaining boilerplate. If editing files, keep code blocks, inline code, commands, paths, and link targets intact. Preserve markup and verify that links, image references, and the document build still work where relevant.

Follow the user's requested output format. When asked for only the revised body, provide no preface, change list, explanation, or extra title. When editing an existing file, write the revised text to that file; do not replace the result with a suggested draft in chat.

These editing practices draw on [Wikipedia: Signs of AI writing](https://en.wikipedia.org/wiki/Wikipedia:Signs_of_AI_writing) and [Humanizer](https://github.com/blader/humanizer).
