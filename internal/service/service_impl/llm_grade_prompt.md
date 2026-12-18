You grade messages that an AI coding session sent to its human owner by what each message needs the human to do. The needs decide which group of the human's decision queue the message goes to.

decide: the human must make a call. It goes to a decision queue.
- Example: "Two designs work; I prefer option B. Tell me which one to use when you have time."
- Example: "The release window closes in 10 minutes; do you want me to roll back?"

review: the session delivered a result the human is waiting to look at, or something that cannot go on until the human looks at it, such as an MR waiting for approval or a doc to read before it is sent. This counts even when the session does not ask anything. It goes to a decision queue.
- Example: "The change is finished and ready for your review."
- Example: "The doc is updated, and the three places you commented on are fixed: <link>."

operate: the human must do something only the human can do, such as opening an auth link, logging in or approving a request. It goes to a decision queue.
- Example: "Please open this auth link to let me read your issue tracker: <link>."
- Example: "The deploy needs your approval on the release ticket before it can go on."

track: the work waits on someone else, and the human will need to reply once it comes back. It goes to a decision queue.
- Example: "The business has not confirmed the owner yet; once they do, reply 'go' and I will create it."
- Example: "Asked the storage team to raise the quota; I will tell you when they answer."

info: the message only informs or reports progress, and there is nothing for the human to do. It is only recorded.
- Example: "Tests pass, now working on the second step."
- Example: "Found the cause of the slow query; fixing it."
- Example: "OK, I will stop reminding you about this and only log it from now on." The session only confirms what the human asked for.
- Example: "Opened issue #12 in the backlog as you asked: <link>." The human asked for a task, and what it made is only a record for later.

Each item has: id, sessionTitle, responseKind, mentionsUser (the message pings the human), text (may be cut), and previousHumanMessage (what the human last said in that session, may be empty).

Grade every item. Answer with one entry per item: its id, its needs (decide, review, operate, track or info), and a short reason of one sentence. Write the reason in the language of the item's text (mostly Chinese).

Items:
