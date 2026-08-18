package com.ailiscan

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.ui.Modifier
import com.ailiscan.runtime.AIRuntimeController
import com.ailiscan.ui.MainScreen

class MainActivity : ComponentActivity() {

    private lateinit var runtimeController: AIRuntimeController

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()

        runtimeController = AIRuntimeController(applicationContext)

        setContent {
            MaterialTheme {
                Surface(modifier = Modifier.fillMaxSize()) {
                    MainScreen(runtimeController = runtimeController)
                }
            }
        }

        runtimeController.start()
    }

    override fun onResume() {
        super.onResume()
        runtimeController.resume()
    }

    override fun onPause() {
        super.onPause()
        runtimeController.pause()
    }

    override fun onDestroy() {
        super.onDestroy()
        runtimeController.stop()
    }
}
