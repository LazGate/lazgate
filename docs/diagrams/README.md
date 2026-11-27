# Architecture Diagrams

The `.dot` files are editable Graphviz sources. Documentation embeds the generated
SVG files, so readers do not need diagram-rendering tools.

After editing a source, regenerate its SVG with Graphviz:

```sh
dot -Tsvg components.en.dot -o components.en.svg
dot -Tsvg components.ru.dot -o components.ru.svg
dot -Tsvg traffic.en.dot -o traffic.en.svg
dot -Tsvg traffic.ru.dot -o traffic.ru.svg
```

Keep the English and Russian diagrams synchronized.
