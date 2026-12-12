Сгенерируй рисунок в Metapost по условию задачи по геометрии. 
Рисунок должен быть в формате .svg

В начале кода metapost нужно определить макрос dot, вот код фрагмента:
```
% --- Определяем dot, т.к. в plain.mp её нет ---
def dot(expr p) =
  fill fullcircle scaled 3pt shifted p;
enddef;
```

Вот условие задачи: {{task_text}} 