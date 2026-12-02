# Paths by entry point

A path is the call tree from one entry point (a function nothing outside tests calls, such as `main` or a handler) down to every change it reaches. Changes reached from several entry points repeat in each path, with progress shared per function, and entry points reaching the same changes merge. The first engine joined changes whose walks reached each other; sibling changes under one caller ended up in separate paths, and cascading changes merged eight of nine changes into one.
