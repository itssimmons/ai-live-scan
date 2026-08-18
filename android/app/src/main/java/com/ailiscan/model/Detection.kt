package com.ailiscan.model

data class Detection(
    val cls: String,
    val confidence: Float,
    val x: Int,
    val y: Int,
    val width: Int,
    val height: Int,
)
